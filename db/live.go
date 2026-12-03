package db

import (
	"encoding/json"
	"time"
)

// LiveTask is one running task in the attack-map snapshot.
type LiveTask struct {
	ID         int64  `json:"id"`
	Title      string `json:"title"`
	Status     string `json:"status"`
	EngineMode string `json:"engine_mode"`
}

// LiveAgent is one sub-agent currently executing an intent.
type LiveAgent struct {
	Worker        string               `json:"worker"`
	TaskID        int64                `json:"task_id"`
	IntentID      int64                `json:"intent_id"`
	IntentSummary string               `json:"intent_summary"`
	State         string               `json:"state"`
	StartedAt     *time.Time           `json:"started_at,omitempty"`
	Assets        []CommandContextAsset `json:"assets"`
}

// LiveTarget is one target asset currently or recently under attack, with
// activity metadata for sizing and coloring the attack-map graph.
type LiveTarget struct {
	AssetID      int64    `json:"asset_id"`
	Type         string   `json:"type"`
	Label        string   `json:"label"`
	Host         string   `json:"host"`
	Company      string   `json:"company,omitempty"`
	ActiveAgents []string `json:"active_agents"`
	RecentTools  []string `json:"recent_tools"`
	FindingCount int      `json:"finding_count"`
	Tested       bool     `json:"tested"`
}

// LiveStats is the analytics strip's data.
type LiveStats struct {
	ActiveTasks      int `json:"active_tasks"`
	RunningIntents   int `json:"running_intents"`
	TotalFindings    int `json:"total_findings"`
	ToolCalls5Min    int `json:"tool_calls_last_5min"`
	AssetsInScope    int `json:"assets_in_scope"`
	AssetsTested     int `json:"assets_tested"`
}

// AttackMapSnapshot is the full response for GET /api/live/attack-map.
type AttackMapSnapshot struct {
	Tasks   []LiveTask   `json:"tasks"`
	Agents  []LiveAgent  `json:"agents"`
	Targets []LiveTarget `json:"targets"`
	Stats   LiveStats    `json:"stats"`
}

// BuildAttackMap queries the current attack state across all running tasks:
// running intents (with their anchored target assets), target metadata, and
// aggregate stats. One round-trip per section; safe to call every few seconds.
func (d *DB) BuildAttackMap() (*AttackMapSnapshot, error) {
	snap := &AttackMapSnapshot{
		Tasks:   []LiveTask{},
		Agents:  []LiveAgent{},
		Targets: []LiveTarget{},
	}

	// 1. Running tasks
	rows, err := d.Query(`
SELECT t.id, COALESCE(t.title,''), t.status, COALESCE(t.engine_mode,'')
FROM tasks t WHERE t.status IN ('running','created')
ORDER BY t.id`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var t LiveTask
		if rows.Scan(&t.ID, &t.Title, &t.Status, &t.EngineMode) == nil {
			snap.Tasks = append(snap.Tasks, t)
		}
	}
	rows.Close()

	if len(snap.Tasks) == 0 {
		snap.Stats = LiveStats{}
		return snap, nil
	}

	// 2. Running intents + their anchored assets (the "who is attacking what")
	rows, err = d.Query(`
SELECT
    COALESCE(a.worker,''),
    e.id AS exploration_id,
    n.id AS intent_id,
    COALESCE(n.payload->>'summary',''),
    COALESCE(n.state,''),
    n.updated_at,
    COALESCE(json_agg(json_build_object(
        'asset_id', ast.id,
        'type', ast.type,
        'label', COALESCE(NULLIF(ast.ip,''), NULLIF(ast.domain,''), NULLIF(ast.url,''), NULLIF(ast.app_name,''), 'asset #' || ast.id::text)
    )) FILTER (WHERE ea.id IS NOT NULL), '[]') AS assets
FROM exploration_nodes n
JOIN explorations e ON e.id = n.exploration_id
JOIN tasks t ON t.exploration_id = e.id AND t.status IN ('running','created')
LEFT JOIN activity a ON a.node_id = n.id AND a.kind = 'tool_use'
    AND a.id = (SELECT MAX(id) FROM activity WHERE node_id = n.id AND kind = 'tool_use')
LEFT JOIN exploration_anchors ea ON ea.node_id = n.id
LEFT JOIN assets ast ON ast.id = ea.asset_id
WHERE n.kind = 'intent' AND n.state IN ('running','open')
GROUP BY COALESCE(a.worker,''), e.id, n.id, n.payload->>'summary', n.state, n.updated_at
ORDER BY n.updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var a LiveAgent
		var assetsJSON string
		var startedAt *time.Time
		if rows.Scan(&a.Worker, &a.TaskID, &a.IntentID, &a.IntentSummary, &a.State, &startedAt, &assetsJSON) == nil {
			a.Assets = []CommandContextAsset{}
			// parse assets JSON (simple approach: query them separately per intent is
			// too slow; the aggregate json_build_object above provides them inline)
			parseAssetsJSON(assetsJSON, &a.Assets)
			snap.Agents = append(snap.Agents, a)
		}
	}
	rows.Close()

	// 3. Target assets from running tasks' scopes + anchors
	rows, err = d.Query(`
SELECT DISTINCT
    ast.id, ast.type,
    COALESCE(NULLIF(ast.ip,''), NULLIF(ast.domain,''), NULLIF(ast.url,''), NULLIF(ast.app_name,''), 'asset #' || ast.id::text) AS label,
    COALESCE(NULLIF(ast.ip,''), NULLIF(ast.domain,''), NULLIF(ast.root_domain,''), '') AS host,
    COALESCE(c.name,'') AS company,
    COALESCE(json_agg(DISTINCT COALESCE(w.worker,'')) FILTER (WHERE w.worker IS NOT NULL), '[]') AS active_agents,
    COALESCE(json_agg(DISTINCT COALESCE(w.tool,'')) FILTER (WHERE w.tool IS NOT NULL), '[]') AS recent_tools,
    (SELECT COUNT(*) FROM findings f WHERE f.id IN (
        SELECT (fn.payload->>'finding_id')::bigint FROM exploration_nodes fn
        WHERE fn.kind = 'finding' AND fn.exploration_id IN (
            SELECT exploration_id FROM tasks WHERE status IN ('running','created')
        )
    ) AND EXISTS (
        SELECT 1 FROM exploration_anchors ea2
        JOIN exploration_nodes fn2 ON fn2.id = ea2.node_id AND fn2.kind = 'finding'
        WHERE ea2.asset_id = ast.id AND fn2.exploration_id IN (
            SELECT exploration_id FROM tasks WHERE status IN ('running','created')
        )
    )) AS finding_count,
    EXISTS (
        SELECT 1 FROM exploration_anchors ea3
        JOIN exploration_nodes n3 ON n3.id = ea3.node_id AND n3.kind IN ('intent','fact')
        WHERE ea3.asset_id = ast.id AND n3.exploration_id IN (
            SELECT exploration_id FROM tasks WHERE status IN ('running','created')
        )
    ) AS tested
FROM assets ast
LEFT JOIN companies c ON c.id = ast.company_id
LEFT JOIN exploration_anchors ea ON ea.asset_id = ast.id
LEFT JOIN exploration_nodes en ON en.id = ea.node_id
LEFT JOIN activity w ON w.node_id = en.id AND w.kind = 'tool_use'
    AND w.created_at > now() - interval '5 minutes'
WHERE ast.id IN (
    -- assets linked to running tasks via task_ids or exploration_anchors
    SELECT a2.id FROM assets a2
    WHERE EXISTS (
        SELECT 1 FROM unnest(a2.task_ids) tid
        JOIN tasks t2 ON t2.id = tid AND t2.status IN ('running','created')
    )
    UNION
    SELECT a3.id FROM assets a3
    JOIN exploration_anchors ea4 ON ea4.asset_id = a3.id
    JOIN exploration_nodes n4 ON n4.id = ea4.node_id
    JOIN explorations e4 ON e4.id = n4.exploration_id
    JOIN tasks t4 ON t4.exploration_id = e4.id AND t4.status IN ('running','created')
)
GROUP BY ast.id, ast.type, c.name
ORDER BY label`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var t LiveTarget
		var agentsJSON, toolsJSON string
		if rows.Scan(&t.AssetID, &t.Type, &t.Label, &t.Host, &t.Company,
			&agentsJSON, &toolsJSON, &t.FindingCount, &t.Tested) == nil {
			parseStringArray(agentsJSON, &t.ActiveAgents)
			parseStringArray(toolsJSON, &t.RecentTools)
			snap.Targets = append(snap.Targets, t)
		}
	}
	rows.Close()

	// 4. Stats
	err = d.QueryRow(`
SELECT
    (SELECT COUNT(*) FROM tasks WHERE status IN ('running','created')),
    (SELECT COUNT(*) FROM exploration_nodes n
     JOIN explorations e ON e.id = n.exploration_id
     JOIN tasks t ON t.exploration_id = e.id AND t.status IN ('running','created')
     WHERE n.kind = 'intent' AND n.state = 'running'),
    (SELECT COUNT(*) FROM findings f
     WHERE f.id IN (
         SELECT (fn.payload->>'finding_id')::bigint FROM exploration_nodes fn
         WHERE fn.kind = 'finding' AND fn.exploration_id IN (
             SELECT exploration_id FROM tasks WHERE status IN ('running','created')
         )
     )),
    (SELECT COUNT(*) FROM activity WHERE kind = 'tool_use' AND created_at > now() - interval '5 minutes'),
    (SELECT COUNT(*) FROM task_scope),
    (SELECT COUNT(DISTINCT ea.asset_id) FROM exploration_anchors ea
     JOIN exploration_nodes n ON n.id = ea.node_id
     JOIN explorations e ON e.id = n.exploration_id
     JOIN tasks t ON t.exploration_id = e.id AND t.status IN ('running','created')
     WHERE n.kind IN ('intent','fact'))`).
		Scan(&snap.Stats.ActiveTasks, &snap.Stats.RunningIntents, &snap.Stats.TotalFindings,
			&snap.Stats.ToolCalls5Min, &snap.Stats.AssetsInScope, &snap.Stats.AssetsTested)
	if err != nil {
		// stats are non-critical; zero-value on error
		snap.Stats = LiveStats{}
	}

	return snap, nil
}

// parseAssetsJSON unmarshals the json_agg result into CommandContextAsset.
// Simple JSON parsing; errors leave the slice empty.
func parseAssetsJSON(s string, out *[]CommandContextAsset) {
	if s == "" || s == "[]" || s == "null" {
		return
	}
	jsonBytes := []byte(s)
	var assets []struct {
		AssetID int64  `json:"asset_id"`
		Type    string `json:"type"`
		Label   string `json:"label"`
	}
	if json.Unmarshal(jsonBytes, &assets) == nil {
		for _, a := range assets {
			*out = append(*out, CommandContextAsset{AssetID: a.AssetID, Type: a.Type, Label: a.Label})
		}
	}
}

// parseStringArray unmarshals a json_agg(DISTINCT text) result.
func parseStringArray(s string, out *[]string) {
	if s == "" || s == "[]" || s == "null" {
		return
	}
	var arr []string
	if json.Unmarshal([]byte(s), &arr) == nil {
		*out = append(*out, arr...)
	}
}

// GlobalRecentActivity returns the most recent activities across ALL
// explorations (not scoped to one task), for the global SSE stream's
// initial replay. Ordered oldest-first so the client receives them in order.
func (d *DB) GlobalRecentActivity(limit int) ([]Activity, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := d.Query(`
SELECT a.id, a.exploration_id, a.node_id, a.worker, a.kind, a.tool, a.tool_use_id,
       a.is_error, a.summary, a.detail, a.metadata,
       a.input_tokens, a.output_tokens, a.cache_read_tokens, a.cache_write_tokens,
       a.created_at, a.main_seg
FROM activity a
WHERE a.id > (SELECT COALESCE(MAX(id),0) - $1 FROM activity WHERE kind IN ('tool_use','tool_result','text'))
ORDER BY a.id ASC
LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Activity
	for rows.Next() {
		var a Activity
		if err := scanActivity(rows, &a); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// scanActivity is a helper for scanning an activity row into the Activity struct.
func scanActivity(rows interface{ Scan(...any) error }, a *Activity) error {
	return rows.Scan(
		&a.ID, &a.NodeID, &a.Worker, &a.Kind, &a.Tool, &a.ToolUseID,
		&a.IsError, &a.Summary, &a.Detail, &a.Metadata,
		&a.InputTokens, &a.OutputTokens, &a.CacheReadTokens, &a.CacheWriteTokens,
		&a.CreatedAt, &a.MainSeg,
	)
}
