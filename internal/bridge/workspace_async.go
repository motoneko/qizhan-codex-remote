package bridge

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Only allocation metadata is persisted. Prompts, credentials and tool output
// are never part of an allocation receipt.
type workspaceTask struct {
	Hash    string          `json:"hash"`
	Cwd     string          `json:"cwd"`
	State   string          `json:"state"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   string          `json:"error,omitempty"`
	Updated int64           `json:"updated"`
}

type workspaceTasks struct {
	mu     sync.Mutex
	run    sync.Mutex
	active map[string]*workspaceTask
}

func (a *Agent) workspaceTaskFile(id string) string {
	return filepath.Join(a.cfg.Journal+".workspaces", Hash(id)+".json")
}
func (a *Agent) saveWorkspaceTask(id string, task *workspaceTask) error {
	task.Updated = time.Now().UnixMilli()
	return WritePrivate(a.workspaceTaskFile(id), Raw(task))
}
func workspaceTaskResult(id string, task *workspaceTask) RPC {
	return RPC{Result: Raw(map[string]any{"operationId": id, "state": task.State, "workspace": task.Result, "error": task.Error, "updated": task.Updated})}
}

func (a *Agent) workspaceOperation(id string, rpc RPC, execute func(context.Context, map[string]any) RPC) RPC {
	if err := ValidateRPC(rpc); err != nil {
		return *Err(err.Error())
	}
	var p map[string]any
	if json.Unmarshal(rpc.Params, &p) != nil || !a.inScope(str(p["cwd"])) {
		return *Err("项目目录未授权")
	}
	status := rpc.Method == "bridge/workspace/status"
	if status {
		id = str(p["operationId"])
	}
	if id == "" || len(id) > 200 {
		return *Err("目录准备编号无效")
	}
	if !status {
		if _, err := parseRepository(p); err != nil {
			return *Err(err.Error())
		}
		role := str(p["role"])
		if !workID.MatchString(str(p["runId"])) || !commitID.MatchString(str(p["sha"])) || (role != "agy-review" && role != "codex-review" && role != "develop") {
			return *Err("隔离工作目录参数无效")
		}
	}
	a.workspaces.mu.Lock()
	defer a.workspaces.mu.Unlock()
	if a.workspaces.active == nil {
		a.workspaces.active = map[string]*workspaceTask{}
	}
	task := a.workspaces.active[id]
	if task == nil {
		if raw, err := ReadPrivate(a.workspaceTaskFile(id)); err == nil {
			task = &workspaceTask{}
			if len(raw) > 128<<10 || json.Unmarshal(raw, task) != nil {
				return *Err("目录准备记录损坏，请在本机核对")
			}
			if task.Cwd != str(p["cwd"]) || (!status && task.Hash != Hash(string(Raw(rpc)))) {
				return *Err("目录准备编号不属于这次操作")
			}
			if task.State == "queued" || task.State == "preparing" {
				task.State = "interrupted"
				task.Error = "连接程序曾重启，目录准备结果未确认；请重试准备新的审查目录"
				if err := a.saveWorkspaceTask(id, task); err != nil {
					return *Err("无法保存目录恢复状态")
				}
			}
		} else if !os.IsNotExist(err) {
			return *Err("无法读取目录准备状态")
		}
	}
	if task != nil {
		if task.Cwd != str(p["cwd"]) || (!status && task.Hash != Hash(string(Raw(rpc)))) {
			return *Err("目录准备编号不属于这次操作")
		}
		return workspaceTaskResult(id, task)
	}
	if status {
		return RPC{Result: Raw(map[string]any{"operationId": id, "state": "not_found"})}
	}
	running := 0
	for _, existing := range a.workspaces.active {
		if existing.State == "queued" || existing.State == "preparing" {
			running++
		}
	}
	if running >= 2 {
		return RPC{Result: Raw(map[string]any{"operationId": id, "state": "busy"})}
	}
	// Record acceptance before launching. Reusing the same ID never starts a
	// second checkout, including after a lost HTTP acknowledgement or restart.
	a.mu.Lock()
	hash := Hash(string(Raw(rpc)))
	if previous := a.seen[id]; previous != "" {
		a.mu.Unlock()
		return *Err("该操作已记录但缺少准备状态，请在本机核对，不能重复执行")
	}
	if len(a.seen) >= 100000 {
		a.mu.Unlock()
		return *Err("指令日志达到安全上限，需要本机维护")
	}
	a.seen[id] = hash
	err := WritePrivate(a.cfg.Journal, Raw(a.seen))
	if err != nil {
		delete(a.seen, id)
	}
	a.mu.Unlock()
	if err != nil {
		return *Err("无法持久化目录准备标识，未执行")
	}
	task = &workspaceTask{Hash: hash, Cwd: str(p["cwd"]), State: "queued"}
	if err := a.saveWorkspaceTask(id, task); err != nil {
		return *Err("无法持久化目录准备状态，未执行")
	}
	a.workspaces.active[id] = task
	go func() {
		// Long worktree checkout must not hold Agent.cmdMu or the 40-second RPC
		// deadline. Serializing allocations still avoids local Git lock contention.
		a.workspaces.run.Lock()
		defer a.workspaces.run.Unlock()
		a.workspaces.mu.Lock()
		task.State = "preparing"
		if err := a.saveWorkspaceTask(id, task); err != nil {
			task.State = "failed"
			task.Error = "无法保存目录准备状态"
			delete(a.workspaces.active, id)
			a.workspaces.mu.Unlock()
			return
		}
		a.workspaces.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		result := execute(ctx, p)
		cancel()
		a.workspaces.mu.Lock()
		defer a.workspaces.mu.Unlock()
		if result.Error != nil {
			task.State = "failed"
			task.Error = result.Error.Message
		} else {
			task.State = "ready"
			task.Result = result.Result
		}
		if err := a.saveWorkspaceTask(id, task); err != nil {
			task.State = "failed"
			task.Error = "目录已准备，但结果保存失败；请在本机核对"
			return
		}
		delete(a.workspaces.active, id)
	}()
	return workspaceTaskResult(id, task)
}
