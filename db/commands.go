package db

import (
	"database/sql"
	"fmt"
	"time"
)

// CommandRecord is a paired tool_use + tool_result from the activity table
// (any tool, not just Bash). Command holds the raw tool input (JSON).
type CommandRecord struct {
	ID        int64     `json:"id"`
	ExpID     int64     `json:"exploration_id"`
	NodeID    int64     `json:"node_id,omitempty"`
	Worker    string    `json:"worker"`
	Tool      string    `json:"tool"`
	Command   string    `json:"command"`
	Output    string    `json:"output"`
	IsError   bool      `json:"is_error"`
	CreatedAt time.Time `json:"created_at"`
}

// CommandFilter carries every structured filter the tool-execution query accepts.
// Zero-value fields are ignored; Q is the free-text keyword (tool name or input).
type CommandFilter struct {
	ExpID   *int64
	Q       string
	Tool    string
	Worker  string
	Intent  int64 // exploration_nodes.id: all tool calls for one attack step
	IsError *bool
	Since   *time.Time
	Until   *time.Time
}

// commandFilter builds the WHERE clause shared by the tool-execution list and
// its per-tool tally, so the summary always describes exactly the rows the table
// pages through. Returns the clause, its args, and the next placeholder index.
func commandFilter(f CommandFilter) (string, []any, int) {
	where := `WHERE u.kind = 'tool_use'`
	args := []any{}
	argN := 1

	if f.ExpID != nil {
		where += fmt.Sprintf(` AND u.exploration_id = $%d`, argN)
		args = append(args, *f.ExpID)
		argN++
	}
	if f.Q != "" {
		where += fmt.Sprintf(` AND (u.tool ILIKE $%d OR u.detail ILIKE $%d)`, argN, argN)
		args = append(args, "%"+f.Q+"%")
		argN++
	}
	if f.Tool != "" {
		where += fmt.Sprintf(` AND u.tool = $%d`, argN)
		args = append(args, f.Tool)
		argN++
	}
	if f.Worker != "" {
		where += fmt.Sprintf(` AND COALESCE(u.worker,'') = $%d`, argN)
		args = append(args, f.Worker)
		argN++
	}
	if f.Intent > 0 {
		where += fmt.Sprintf(` AND COALESCE(u.node_id,0) = $%d`, argN)
		args = append(args, f.Intent)
		argN++
	}
	if f.IsError != nil {
		where += fmt.Sprintf(` AND COALESCE(r.is_error,false) = $%d`, argN)
		args = append(args, *f.IsError)
		argN++
	}
	if f.Since != nil {
		where += fmt.Sprintf(` AND u.created_at >= $%d`, argN)
		args = append(args, *f.Since)
		argN++
	}
	if f.Until != nil {
		where += fmt.Sprintf(` AND u.created_at < $%d`, argN)
		args = append(args, *f.Until)
		argN++
	}
	return where, args, argN
}

// ToolStat is one tool's execution tally for the usage summary.
type ToolStat struct {
	Tool   string `json:"tool"`
	Total  int    `json:"total"`
	Errors int    `json:"errors"`
}

// ToolStats counts executions grouped by tool under the same filters
// ListCommands takes. Unpaginated on purpose: the tally describes the whole
// filtered set, not the page currently on screen.
func (d *DB) ToolStats(f CommandFilter) ([]ToolStat, error) {
	where, args, _ := commandFilter(f)

	rows, err := d.Query(`
SELECT COALESCE(NULLIF(u.tool,''),'-') AS tool, COUNT(*) AS total,
       COUNT(*) FILTER (WHERE COALESCE(r.is_error,false)) AS errors
FROM activity u
LEFT JOIN activity r ON r.tool_use_id = u.tool_use_id AND r.kind = 'tool_result'
`+where+`
GROUP BY 1
ORDER BY total DESC, tool ASC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []ToolStat{}
	for rows.Next() {
		var s ToolStat
		if err := rows.Scan(&s.Tool, &s.Total, &s.Errors); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ListCommands returns tool executions (tool_use + paired tool_result) across all
// explorations, with structured filtering and pagination. Covers every tool.
func (d *DB) ListCommands(f CommandFilter, page, size int) ([]CommandRecord, int, error) {
	if size <= 0 {
		size = 50
	}
	if page < 0 {
		page = 0
	}
	offset := page * size

	where, args, argN := commandFilter(f)

	// count
	var total int
	countQ := `SELECT COUNT(*) FROM activity u LEFT JOIN activity r
		ON r.tool_use_id = u.tool_use_id AND r.kind = 'tool_result' ` + where
	if err := d.QueryRow(countQ, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	// data query: join tool_use with its tool_result
	dataQ := `
SELECT u.id, u.exploration_id, COALESCE(u.node_id,0), COALESCE(u.worker,''), COALESCE(u.tool,''), COALESCE(u.detail,''),
       COALESCE(r.detail,''), COALESCE(r.is_error, false), u.created_at
FROM activity u
LEFT JOIN activity r ON r.tool_use_id = u.tool_use_id AND r.kind = 'tool_result'
` + where + `
ORDER BY u.id DESC
LIMIT $` + fmt.Sprintf("%d", argN) + ` OFFSET $` + fmt.Sprintf("%d", argN+1)

	args = append(args, size, offset)
	rows, err := d.Query(dataQ, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := []CommandRecord{}
	for rows.Next() {
		var c CommandRecord
		if err := rows.Scan(&c.ID, &c.ExpID, &c.NodeID, &c.Worker, &c.Tool, &c.Command, &c.Output, &c.IsError, &c.CreatedAt); err != nil {
			return nil, 0, err
		}
		out = append(out, c)
	}
	return out, total, rows.Err()
}

// CommandContextAsset is a target asset anchored to the intent that produced the
// tool call — the "what was being attacked" dimension.
type CommandContextAsset struct {
	AssetID int64  `json:"asset_id"`
	Type    string `json:"type"`
	Label   string `json:"label"`
}

// CommandContextFinding is a finding yielded by the intent's exploration chain.
type CommandContextFinding struct {
	FindingID int64  `json:"finding_id"`
	Title     string `json:"title"`
	Severity  string `json:"severity"`
}

// CommandContextTraffic is a recorded HTTP exchange bound (via finding traffic
// bindings) to a finding on this chain.
type CommandContextTraffic struct {
	TrafficID string `json:"traffic_id"`
	Method    string `json:"method"`
	URL       string `json:"url"`
	Status    int    `json:"status"`
}

// CommandContext is the full attribution package for a single tool call:
// the intent (attack step), the task, the anchored target assets, any findings
// the chain produced, and any traffic evidence bound to those findings.
type CommandContext struct {
	Command  CommandRecord           `json:"command"`
	Intent   *CommandContextIntent   `json:"intent,omitempty"`
	Task     *CommandContextTask     `json:"task,omitempty"`
	Assets   []CommandContextAsset   `json:"assets"`
	Findings []CommandContextFinding `json:"findings"`
	Traffic  []CommandContextTraffic `json:"traffic"`
}

// CommandContextIntent describes the exploration node (attack step) the tool
// call belongs to.
type CommandContextIntent struct {
	ID      int64  `json:"id"`
	Kind    string `json:"kind"`
	Summary string `json:"summary"`
	State   string `json:"state"`
}

// CommandContextTask describes the task the tool call ran under.
type CommandContextTask struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

// GetCommandContext builds the full attribution context for one tool call.
func (d *DB) GetCommandContext(activityID int64) (*CommandContext, error) {
	ctx := &CommandContext{Assets: []CommandContextAsset{}, Findings: []CommandContextFinding{}, Traffic: []CommandContextTraffic{}}

	// 1. Load the tool_use row + its paired tool_result
	err := d.QueryRow(`
SELECT u.id, u.exploration_id, COALESCE(u.node_id,0), COALESCE(u.worker,''), COALESCE(u.tool,''), COALESCE(u.detail,''),
       COALESCE(r.detail,''), COALESCE(r.is_error, false), u.created_at
FROM activity u
LEFT JOIN activity r ON r.tool_use_id = u.tool_use_id AND r.kind = 'tool_result'
WHERE u.id = $1 AND u.kind = 'tool_use'`, activityID).
		Scan(&ctx.Command.ID, &ctx.Command.ExpID, &ctx.Command.NodeID, &ctx.Command.Worker,
			&ctx.Command.Tool, &ctx.Command.Command, &ctx.Command.Output, &ctx.Command.IsError, &ctx.Command.CreatedAt)
	if err != nil {
		return nil, err
	}

	// 2. Intent node (if the tool call belongs to one)
	if ctx.Command.NodeID > 0 {
		var intent CommandContextIntent
		if err := d.QueryRow(`
SELECT id, kind, COALESCE(payload->>'summary',''), COALESCE(state,'')
FROM exploration_nodes WHERE id = $1`, ctx.Command.NodeID).
			Scan(&intent.ID, &intent.Kind, &intent.Summary, &intent.State); err == nil {
			ctx.Intent = &intent
		}
	}

	// 3. Task
	var task CommandContextTask
	if err := d.QueryRow(`
SELECT t.id, COALESCE(t.title,'') FROM tasks t
JOIN explorations e ON e.id = $1 AND t.exploration_id = e.id
LIMIT 1`, ctx.Command.ExpID).
		Scan(&task.ID, &task.Title); err == nil {
		ctx.Task = &task
	}

	// 4. Anchored assets for the intent node
	if ctx.Command.NodeID > 0 {
		rows, err := d.Query(`
SELECT a.id, a.type,
       COALESCE(NULLIF(a.ip,''), NULLIF(a.domain,''), NULLIF(a.url,''), NULLIF(a.app_name,''), 'asset #' || a.id::text) AS label
FROM exploration_anchors ea
JOIN assets a ON a.id = ea.asset_id
WHERE ea.node_id = $1
ORDER BY a.id`, ctx.Command.NodeID)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var a CommandContextAsset
				if rows.Scan(&a.AssetID, &a.Type, &a.Label) == nil {
					ctx.Assets = append(ctx.Assets, a)
				}
			}
		}
	}

	// 5. Findings yielded by this intent node (or its descendants)
	if ctx.Command.NodeID > 0 {
		rows, err := d.Query(`
SELECT DISTINCT f.id, COALESCE(f.title,''), COALESCE(f.severity,'')
FROM findings f
JOIN exploration_nodes fn ON fn.kind = 'finding' AND fn.payload->>'finding_id' = f.id::text
WHERE fn.id IN (
    SELECT descendant.id FROM exploration_nodes descendant
    WHERE descendant.id = $1
       OR descendant.id IN (
           SELECT target FROM exploration_edges
           WHERE source = $1 AND rel IN ('yields','derives','proves')
       )
)`, ctx.Command.NodeID)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var fd CommandContextFinding
				if rows.Scan(&fd.FindingID, &fd.Title, &fd.Severity) == nil {
					ctx.Findings = append(ctx.Findings, fd)
				}
			}
		}
	}

	// 6. Traffic evidence bound to those findings
	if len(ctx.Findings) > 0 {
		rows, err := d.Query(`
SELECT DISTINCT ts.source_traffic_id, COALESCE(ts.method,''), COALESCE(ts.url,''), COALESCE(ts.status,0)
FROM finding_traffic_bindings ftb
JOIN traffic_evidence_snapshots ts ON ts.id = ftb.snapshot_id
WHERE ftb.finding_id = ANY($1)`, findingIDs(ctx.Findings))
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var t CommandContextTraffic
				if rows.Scan(&t.TrafficID, &t.Method, &t.URL, &t.Status) == nil {
					ctx.Traffic = append(ctx.Traffic, t)
				}
			}
		}
	}

	return ctx, nil
}

func findingIDs(fs []CommandContextFinding) []int64 {
	ids := make([]int64, len(fs))
	for i, f := range fs {
		ids[i] = f.FindingID
	}
	return ids
}

// FindingToolCall is one tool call in a finding's attack-path chain.
type FindingToolCall struct {
	ActivityID    int64     `json:"activity_id"`
	Tool          string    `json:"tool"`
	Worker        string    `json:"worker"`
	Summary       string    `json:"summary"`
	DetailPreview string    `json:"detail_preview"`
	Timestamp     time.Time `json:"timestamp"`
	NodeID        int64     `json:"node_id"`
}

// FindingToolCalls walks the exploration graph backward from a finding's node
// through derived_from/proves/spawns edges, collecting every tool_use activity
// along the ancestor chain. This is the "attack path" — the ordered sequence of
// tool calls that led to the finding.
func (d *DB) FindingToolCalls(findingID int64) ([]FindingToolCall, error) {
	// Find the finding's exploration node, then walk ancestors via recursive CTE
	rows, err := d.Query(`
WITH RECURSIVE ancestors AS (
    -- seed: the finding's own node
    SELECT n.id, n.kind, n.created_at
    FROM exploration_nodes n
    WHERE n.kind = 'finding'
      AND n.payload->>'finding_id' = $1::text
    UNION ALL
    -- walk backward through the graph
    SELECT e.source, src.kind, src.created_at
    FROM exploration_edges e
    JOIN exploration_nodes src ON src.id = e.source
    JOIN ancestors a ON e.target = a.id
    WHERE e.rel IN ('derived_from','proves','spawns','yields')
)
SELECT DISTINCT a.id, COALESCE(a.tool,''), COALESCE(a.worker,''),
       COALESCE(a.summary,''), LEFT(COALESCE(a.detail,''), 500),
       a.created_at, COALESCE(a.node_id,0)
FROM activity a
JOIN ancestors anc ON a.node_id = anc.id
WHERE a.kind = 'tool_use'
ORDER BY a.created_at ASC`, findingID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []FindingToolCall{}
	for rows.Next() {
		var c FindingToolCall
		if err := rows.Scan(&c.ActivityID, &c.Tool, &c.Worker, &c.Summary, &c.DetailPreview, &c.Timestamp, &c.NodeID); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// LLMRecord is one recorded LLM API call (request + response).
type LLMRecord struct {
	ID           int64     `json:"id"`
	Ts           time.Time `json:"ts"`
	Model        string    `json:"model"`
	ProfileName  string    `json:"profile_name"`
	SessionID    string    `json:"session_id"`
	TaskID       string    `json:"task_id"`
	Worker       string    `json:"worker"`
	LatencyMs    int       `json:"latency_ms"`
	InputTokens  int       `json:"input_tokens"`
	OutputTokens int       `json:"output_tokens"`
	CacheRead    int       `json:"cache_read"`
	CacheWrite   int       `json:"cache_write"`
	Status       string    `json:"status"`
	Error        string    `json:"error,omitempty"`
	RequestBody  string    `json:"request_body,omitempty"`
	ResponseBody string    `json:"response_body,omitempty"`
	// RawRequest / RawResponse are the untouched HTTP bodies exchanged with the
	// provider — the request as buildBody() sent it (full tool schemas included)
	// and the raw SSE frames. RequestBody/ResponseBody above are the normalized
	// view, which drops tool schemas and tool_use blocks entirely. Empty for
	// records written before this was added, or when the call never reached HTTP.
	RawRequest  string `json:"raw_request,omitempty"`
	RawResponse string `json:"raw_response,omitempty"`
}

const llmRecordsSchema = `
CREATE TABLE IF NOT EXISTS llm_records (
    id            BIGSERIAL PRIMARY KEY,
    ts            TIMESTAMPTZ DEFAULT now(),
    model         TEXT,
    profile_name  TEXT,
    session_id    TEXT,
    task_id       TEXT,
    worker        TEXT,
    latency_ms    INTEGER,
    input_tokens  INTEGER,
    output_tokens INTEGER,
    cache_read    INTEGER,
    cache_write   INTEGER,
    status        TEXT,
    error         TEXT,
    request_body  TEXT,
    response_body TEXT,
    raw_request   TEXT,
    raw_response  TEXT
);
CREATE INDEX IF NOT EXISTS idx_llm_records_ts ON llm_records(ts);
CREATE INDEX IF NOT EXISTS idx_llm_records_session ON llm_records(session_id);
`

// llmRecordsMigrate adds new columns to existing tables.
const llmRecordsMigrate = `
ALTER TABLE llm_records ADD COLUMN IF NOT EXISTS task_id TEXT;
ALTER TABLE llm_records ADD COLUMN IF NOT EXISTS worker TEXT;
ALTER TABLE llm_records ADD COLUMN IF NOT EXISTS profile_name TEXT;
ALTER TABLE llm_records ADD COLUMN IF NOT EXISTS raw_request TEXT;
ALTER TABLE llm_records ADD COLUMN IF NOT EXISTS raw_response TEXT;
`

// EnsureLLMRecordsTable creates the llm_records table if it does not exist.
func (d *DB) EnsureLLMRecordsTable() error {
	tx, err := d.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	if err := coordinateWithSchemaMigration(tx); err != nil {
		return err
	}
	if _, err := tx.Exec(llmRecordsSchema); err != nil {
		return err
	}
	if _, err := tx.Exec(llmRecordsMigrate); err != nil {
		return err
	}
	return tx.Commit()
}

// InsertLLMRecord stores one LLM call record.
func (d *DB) InsertLLMRecord(r *LLMRecord) error {
	_, err := d.Exec(`
INSERT INTO llm_records(model, profile_name, session_id, task_id, worker, latency_ms, input_tokens, output_tokens, cache_read, cache_write, status, error, request_body, response_body, raw_request, raw_response)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
		r.Model, nullIfEmpty(r.ProfileName), r.SessionID, nullIfEmpty(r.TaskID), nullIfEmpty(r.Worker),
		r.LatencyMs, r.InputTokens, r.OutputTokens, r.CacheRead, r.CacheWrite,
		r.Status, nullIfEmpty(r.Error), nullIfEmpty(r.RequestBody), nullIfEmpty(r.ResponseBody),
		nullIfEmpty(r.RawRequest), nullIfEmpty(r.RawResponse))
	return err
}

// ListLLMRecords returns paginated LLM records with optional filters.
func (d *DB) ListLLMRecords(model, session, task string, page, size int) ([]LLMRecord, int, error) {
	if size <= 0 {
		size = 50
	}
	if page < 0 {
		page = 0
	}
	offset := page * size

	where := `WHERE true`
	args := []any{}
	argN := 1
	if model != "" {
		where += fmt.Sprintf(` AND model = $%d`, argN)
		args = append(args, model)
		argN++
	}
	if session != "" {
		where += fmt.Sprintf(` AND session_id ILIKE $%d`, argN)
		args = append(args, "%"+session+"%")
		argN++
	}
	if task != "" {
		where += fmt.Sprintf(` AND COALESCE(task_id,'') = $%d`, argN)
		args = append(args, task)
		argN++
	}

	var total int
	if err := d.QueryRow(`SELECT COUNT(*) FROM llm_records `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	dataQ := `SELECT id, ts, COALESCE(model,''), COALESCE(profile_name,''), COALESCE(session_id,''), COALESCE(task_id,''), COALESCE(worker,''),
		COALESCE(latency_ms,0), COALESCE(input_tokens,0), COALESCE(output_tokens,0), COALESCE(cache_read,0), COALESCE(cache_write,0),
		COALESCE(status,''), COALESCE(error,'')
		FROM llm_records ` + where + ` ORDER BY id DESC LIMIT $` + fmt.Sprintf("%d", argN) + ` OFFSET $` + fmt.Sprintf("%d", argN+1)
	args = append(args, size, offset)

	rows, err := d.Query(dataQ, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := []LLMRecord{}
	for rows.Next() {
		var r LLMRecord
		if err := rows.Scan(&r.ID, &r.Ts, &r.Model, &r.ProfileName, &r.SessionID, &r.TaskID, &r.Worker, &r.LatencyMs,
			&r.InputTokens, &r.OutputTokens, &r.CacheRead, &r.CacheWrite, &r.Status, &r.Error); err != nil {
			return nil, 0, err
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

// ModelTokenStat is one model's aggregated token usage for a task, summed from the
// llm_usage metering ledger (see db/llm_usage.go). Calls is the number of LLM calls
// that hit this model.
type ModelTokenStat struct {
	Model            string `json:"model"`
	Calls            int    `json:"calls"`
	InputTokens      int    `json:"input_tokens"`
	OutputTokens     int    `json:"output_tokens"`
	CacheReadTokens  int    `json:"cache_read_tokens"`
	CacheWriteTokens int    `json:"cache_write_tokens"`
}

// LLMTask is one distinct task with its LLM-record count.
type LLMTask struct {
	TaskID string `json:"task_id"`
	Count  int    `json:"count"`
}

// LLMTasks returns distinct non-empty task_ids with record counts, most recent
// first — powers the LLM-records page's task picker.
func (d *DB) LLMTasks() ([]LLMTask, error) {
	rows, err := d.Query(`SELECT task_id, COUNT(*) AS n FROM llm_records
WHERE COALESCE(task_id,'') <> '' GROUP BY task_id ORDER BY MAX(id) DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LLMTask
	for rows.Next() {
		var t LLMTask
		if err := rows.Scan(&t.TaskID, &t.Count); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// DeleteLLMRecords removes every LLM record for one exact task_id — the same
// match the page's task picker/filter uses. Returns rows deleted.
func (d *DB) DeleteLLMRecords(task string) (int64, error) {
	res, err := d.Exec(`DELETE FROM llm_records WHERE COALESCE(task_id,'') = $1`, task)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// GetLLMRecord returns a single LLM record with full request/response bodies.
func (d *DB) GetLLMRecord(id int64) (*LLMRecord, error) {
	var r LLMRecord
	var reqBody, respBody, rawReq, rawResp sql.NullString
	err := d.QueryRow(`SELECT id, ts, COALESCE(model,''), COALESCE(profile_name,''), COALESCE(session_id,''), COALESCE(task_id,''), COALESCE(worker,''),
		COALESCE(latency_ms,0), COALESCE(input_tokens,0), COALESCE(output_tokens,0), COALESCE(cache_read,0), COALESCE(cache_write,0),
		COALESCE(status,''), COALESCE(error,''), request_body, response_body, raw_request, raw_response
		FROM llm_records WHERE id=$1`, id).
		Scan(&r.ID, &r.Ts, &r.Model, &r.ProfileName, &r.SessionID, &r.TaskID, &r.Worker, &r.LatencyMs,
			&r.InputTokens, &r.OutputTokens, &r.CacheRead, &r.CacheWrite, &r.Status, &r.Error,
			&reqBody, &respBody, &rawReq, &rawResp)
	if err != nil {
		return nil, err
	}
	r.RequestBody = reqBody.String
	r.ResponseBody = respBody.String
	r.RawRequest = rawReq.String
	r.RawResponse = rawResp.String
	return &r, nil
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}
