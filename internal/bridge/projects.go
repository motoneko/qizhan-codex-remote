package bridge

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"
)

const catalogTTL = 5 * time.Minute
const recentWindow = 30 * 24 * time.Hour
const projectPageSize = 5

// Catalogs are local, short-lived snapshots. Only directory names and counts
// leave the agent until the user expands a directory. Handle serializes access.
type projectCatalog struct {
	created time.Time
	cutoff  int64
	rows    map[string][]json.RawMessage
}
type projectDirectory struct {
	Path  string `json:"path"`
	Count int    `json:"count"`
}
type projectThread struct {
	ID         string          `json:"id"`
	Cwd        string          `json:"cwd"`
	UpdatedAt  int64           `json:"updatedAt"`
	Name       string          `json:"name,omitempty"`
	Preview    string          `json:"preview,omitempty"`
	Status     json.RawMessage `json:"status"`
	Opened     bool            `json:"opened,omitempty"`
	OpenSource string          `json:"openSource,omitempty"`
	Ephemeral  bool            `json:"ephemeral,omitempty"`
}

func (a *Agent) projectDirectories(ctx context.Context, c *Client, p map[string]any, now time.Time) RPC {
	mode, _ := p["mode"].(string)
	if mode != "active" && mode != "archived" && mode != "loaded" {
		return *Err("请选择有效的会话范围")
	}
	search, _ := p["search"].(string)
	if len([]rune(search)) > 200 {
		return *Err("搜索内容最多 200 字")
	}
	cat := &projectCatalog{created: now, cutoff: now.Add(-recentWindow).Unix(), rows: map[string][]json.RawMessage{}}
	seenIDs := map[string]bool{}
	cursors := map[string]bool{}
	cursor := ""
	bytes, scanned := 0, 0
	for page := 0; ; page++ {
		if page >= 100 {
			return *Err("目录扫描达到上限，请缩小搜索范围后重试")
		}
		params := map[string]any{"limit": 100, "cursor": nil}
		if cursor != "" {
			params["cursor"] = cursor
		}
		method := "thread/list"
		if mode == "loaded" {
			method = "thread/loaded/list"
		} else {
			params["archived"] = mode == "archived"
			params["modelProviders"] = []string{}
			params["sortKey"] = "updated_at"
			params["sortDirection"] = "desc"
			params["useStateDbOnly"] = true
			if search != "" {
				params["searchTerm"] = search
			}
		}
		reply, err := c.Call(ctx, method, params)
		if err != nil {
			return *Err("读取目录中断，请刷新后重试")
		}
		if reply.Error != nil {
			return reply
		}
		var batch struct {
			Data       []json.RawMessage `json:"data"`
			NextCursor string            `json:"nextCursor"`
		}
		if json.Unmarshal(reply.Result, &batch) != nil {
			return *Err("无法解析目录信息")
		}
		reachedCutoff := false
		for _, raw := range batch.Data {
			scanned++
			if scanned > 10000 {
				return *Err("目录扫描达到上限，请缩小搜索范围后重试")
			}
			if mode == "loaded" {
				var id string
				if json.Unmarshal(raw, &id) != nil {
					return *Err("无法解析已打开会话")
				}
				reply, err = c.Call(ctx, "thread/read", map[string]any{"threadId": id, "includeTurns": false})
				if err != nil {
					return *Err("读取已打开会话中断，请刷新后重试")
				}
				// Loaded threads can close during enumeration; skip their stale IDs.
				if reply.Error != nil {
					continue
				}
				var detail struct {
					Thread json.RawMessage `json:"thread"`
				}
				if json.Unmarshal(reply.Result, &detail) != nil {
					return *Err("无法解析会话目录")
				}
				raw = detail.Thread
			}
			var t projectThread
			if json.Unmarshal(raw, &t) != nil {
				return *Err("无法解析会话目录")
			}
			if t.UpdatedAt > 0 && t.UpdatedAt < cat.cutoff {
				if mode != "loaded" {
					reachedCutoff = true
				}
				continue
			}
			if t.UpdatedAt == 0 || t.ID == "" || seenIDs[t.ID] || !a.inScope(t.Cwd) {
				continue
			}
			if mode == "loaded" && search != "" && !strings.Contains(strings.ToLower(t.Name+" "+t.Preview), strings.ToLower(search)) {
				continue
			}
			seenIDs[t.ID] = true
			// Do not cache transcripts or unused native configuration.
			raw = Raw(t)
			bytes += len(raw)
			if bytes > 4<<20 || len(seenIDs) > 5000 {
				return *Err("目录过大，请缩小搜索范围后重试")
			}
			cat.rows[t.Cwd] = append(cat.rows[t.Cwd], raw)
		}
		if batch.NextCursor == "" || reachedCutoff {
			break
		}
		if cursors[batch.NextCursor] {
			return *Err("会话分页游标重复，请刷新后重试")
		}
		cursors[batch.NextCursor] = true
		cursor = batch.NextCursor
	}
	dirs := []projectDirectory{}
	for path, rows := range cat.rows {
		sort.SliceStable(rows, func(i, j int) bool {
			var a, b projectThread
			json.Unmarshal(rows[i], &a)
			json.Unmarshal(rows[j], &b)
			if a.UpdatedAt == b.UpdatedAt {
				return a.ID < b.ID
			}
			return a.UpdatedAt > b.UpdatedAt
		})
		dirs = append(dirs, projectDirectory{path, len(rows)})
	}
	sort.Slice(dirs, func(i, j int) bool { return dirs[i].Path < dirs[j].Path })
	if a.catalogs == nil {
		a.catalogs = map[string]*projectCatalog{}
	}
	for key, old := range a.catalogs {
		if now.Sub(old.created) >= catalogTTL {
			delete(a.catalogs, key)
		}
	}
	for len(a.catalogs) >= 4 {
		oldest := ""
		for key, old := range a.catalogs {
			if oldest == "" || old.created.Before(a.catalogs[oldest].created) {
				oldest = key
			}
		}
		delete(a.catalogs, oldest)
	}
	token := Token()
	a.catalogs[token] = cat
	return RPC{Result: Raw(map[string]any{"snapshot": token, "directories": dirs, "cutoff": cat.cutoff, "generatedAt": now.Unix()})}
}

func (a *Agent) projectThreads(p map[string]any, now time.Time) RPC {
	token, _ := p["snapshot"].(string)
	cwd, _ := p["cwd"].(string)
	cat := a.catalogs[token]
	if cat == nil || now.Sub(cat.created) >= catalogTTL {
		return *Err("目录快照已过期，请刷新会话列表")
	}
	if !a.inScope(cwd) {
		return *Err("项目目录未授权")
	}
	rows, ok := cat.rows[cwd]
	if !ok {
		return *Err("目录不在当前列表中")
	}
	cursor, _ := p["cursor"].(string)
	offset := 0
	if cursor != "" {
		var err error
		offset, err = strconv.Atoi(cursor)
		if err != nil || offset < 0 || offset >= len(rows) || offset%projectPageSize != 0 {
			return *Err("无效的分页位置")
		}
	}
	// Apply the moving cutoff again so an open snapshot cannot expose older rows.
	eligible := []json.RawMessage{}
	for _, row := range rows {
		var t projectThread
		json.Unmarshal(row, &t)
		if t.UpdatedAt >= now.Add(-recentWindow).Unix() {
			eligible = append(eligible, row)
		}
	}
	end := offset + projectPageSize
	if end > len(eligible) {
		end = len(eligible)
	}
	if offset > end {
		offset = end
	}
	var next any
	if end < len(eligible) {
		next = strconv.Itoa(end)
	}
	return RPC{Result: Raw(map[string]any{"data": eligible[offset:end], "nextCursor": next, "total": len(eligible)})}
}
