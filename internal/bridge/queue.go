package bridge

import (
	"context"
	"encoding/json"
	"time"
)

type Queued struct {
	ID          string `json:"id"`
	ThreadID    string `json:"threadId"`
	WaitForTurn string `json:"waitForTurn"`
	Input       any    `json:"input"`
	Status      string `json:"status"`
}

func (a *Agent) queueSnapshot() []Queued {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := append([]Queued{}, a.queue...)
	return out
}
func (a *Agent) saveQueue() error { return WritePrivate(a.cfg.Journal+".queue", Raw(a.queue)) }
func (a *Agent) queueCommand(ctx context.Context, c *Client, id, method string, p map[string]any) RPC {
	tid, _ := p["threadId"].(string)
	if method == "bridge/queue/add" {
		wait, _ := p["waitForTurn"].(string)
		if wait == "" || tid == "" {
			return *Err("需要指定正在执行的任务")
		}
		r, e := c.Call(ctx, "thread/turns/list", map[string]any{"threadId": tid, "limit": 1, "sortDirection": "desc"})
		var v struct {
			Data []struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			} `json:"data"`
		}
		if e != nil || r.Error != nil || json.Unmarshal(r.Result, &v) != nil || len(v.Data) == 0 || v.Data[0].ID != wait || v.Data[0].Status != "inProgress" {
			return *Err("任务已经变化，请同步后重新排队")
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if len(a.queue) >= 100 {
			return *Err("队列已满，请清理已结束的条目")
		}
		a.queue = append(a.queue, Queued{id, tid, wait, p["input"], "queued"})
		if a.saveQueue() != nil {
			a.queue = a.queue[:len(a.queue)-1]
			return *Err("无法保存队列")
		}
		return RPC{Result: Raw(map[string]string{"id": id, "status": "queued"})}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	qid, _ := p["id"].(string)
	for i, q := range a.queue {
		if q.ID == qid && q.ThreadID == tid {
			if q.Status == "submitting" {
				return *Err("任务正在提交，请同步后中断")
			}
			old := append([]Queued{}, a.queue...)
			a.queue = append(a.queue[:i], a.queue[i+1:]...)
			if a.saveQueue() != nil {
				a.queue = old
				return *Err("无法保存队列")
			}
			return RPC{Result: Raw(map[string]bool{"ok": true})}
		}
	}
	return *Err("队列条目不存在")
}
func (a *Agent) advanceQueue(ev RPC) {
	a.cmdMu.Lock()
	defer a.cmdMu.Unlock()
	var p struct {
		ThreadID string `json:"threadId"`
		Turn     struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"turn"`
	}
	if json.Unmarshal(ev.Params, &p) != nil {
		return
	}
	a.mu.Lock()
	idx := -1
	for i, q := range a.queue {
		if q.ThreadID == p.ThreadID && q.WaitForTurn == p.Turn.ID && q.Status == "queued" {
			if p.Turn.Status != "completed" {
				a.queue[i].Status = "paused: previous turn did not complete"
			} else if idx < 0 {
				idx = i
			}
		}
	}
	if idx < 0 {
		a.saveQueue()
		a.mu.Unlock()
		return
	}
	q := a.queue[idx]
	c := a.client
	if c == nil {
		a.mu.Unlock()
		return
	}
	a.queue[idx].Status = "submitting"
	if a.saveQueue() != nil {
		a.queue[idx].Status = "paused: persistence failed"
		a.mu.Unlock()
		return
	}
	a.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	r, e := c.Call(ctx, "turn/start", map[string]any{"threadId": q.ThreadID, "input": q.Input, "clientUserMessageId": q.ID})
	a.mu.Lock()
	defer a.mu.Unlock()
	if e != nil || r.Error != nil {
		a.queue[idx].Status = "uncertain: inspect session before retry"
	} else {
		a.queue[idx].Status = "submitted"
		var out struct {
			Turn struct {
				ID string `json:"id"`
			} `json:"turn"`
		}
		json.Unmarshal(r.Result, &out)
		for i := range a.queue {
			if a.queue[i].ThreadID == q.ThreadID && a.queue[i].WaitForTurn == p.Turn.ID && a.queue[i].Status == "queued" {
				a.queue[i].WaitForTurn = out.Turn.ID
			}
		}
	}
	a.saveQueue()
}
