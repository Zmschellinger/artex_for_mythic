package agent

import (
	"encoding/json"
	"fmt"

	"github.com/Autumn-27/artex/db"
	actool "github.com/Autumn-27/norma/tool"
)

const findingIDGuidance = "\n\n**Finding ID conventions**: finding_id is the standalone finding record ID; finding_node_id is the exploration node ID. The id returned by list_findings / list_task_findings / node_detail / get_task_node_detail remains the exploration node ID — read the standalone number from the finding_id in the same response. get_finding_traffic / bind_finding_traffic take the standalone finding_id. The legacy update_finding_report's finding_id parameter still takes finding_node_id. Do not use the number on the first line of report_finding output for the evidence tools, and do not guess other numbers after an ID error."

// The server supplies the persisted setting. A missing setting/host is off.
// Consulted at assembly and again on writes so an already-running session
// cannot keep binding after the user switches the feature off.
var FindingTrafficBindingEnabled func() bool

func findingTrafficBindingEnabled() bool {
	return FindingTrafficBindingEnabled != nil && FindingTrafficBindingEnabled()
}

// Applied after ToolResolve: user descriptions and prompts remain intact, while
// all actual reporters (including Planner and custom chat agents) see the same
// API contract. Disabled/unbound tools are never reintroduced here.
func findingWorkflowTools(agentKey string, tools []actool.CoreTool) ([]actool.CoreTool, string) {
	if !findingTrafficBindingEnabled() {
		out := make([]actool.CoreTool, 0, len(tools))
		for _, tool := range tools {
			if tool.Name() == "bind_finding_traffic" {
				continue
			}
			if agentKey == "reporter" && (tool.Name() == "traffic_search" || tool.Name() == "traffic_get" || tool.Name() == "traffic_blob") {
				continue
			}
			switch tool.Name() {
			case "report_finding", "add_hint", "add_task_hint":
				// Work on a copy: toggling back on must restore the original schema.
				raw, _ := json.Marshal(tool.InputSchema())
				var schema map[string]any
				if json.Unmarshal(raw, &schema) == nil {
					stripTrafficParameters(schema)
					tool = DecorateTool(tool, tool.Description(), schema)
				}
			}
			out = append(out, tool)
		}
		return out, ""
	}
	out := append([]actool.CoreTool(nil), tools...)
	has := map[string]bool{}
	for i, tool := range out {
		has[tool.Name()] = true
		note := ""
		switch tool.Name() {
		case "report_finding":
			note = "\nBy default the reporter agent verifies and binds traffic before writing the report. The reporting agent keeps the verification commands, key output, and any existing real traffic IDs with their roles in evidence, so the reporter agent can check them against the execution records; no extra traffic search is needed just for binding. Explicit immediate binding is still supported: traffic_refs or evidence_hint_id may submit already-verified references — the latter reads the structured references of the given hint in this task; if either is invalid, the whole report call fails. TCP/no-capture findings do not need these optional parameters. The returned finding_id and finding_node_id denote the standalone record and the exploration node respectively."
		case "add_hint", "add_task_hint":
			note = "\nWhen handing over a confirmed finding, keep the verified traffic's ID, role, note, and order in the corresponding hint's traffic_refs (a single reference goes at the top level, batches go in the matching hints element), and state in text which specific finding it proves. The caller must not hand over only text and drop existing traffic references. Unverified candidates must not be passed as evidence."
		case "get_finding_traffic", "bind_finding_traffic", "list_findings", "list_task_findings", "node_detail", "get_task_node_detail", "update_finding_report":
			note = findingIDGuidance
		}
		if note != "" {
			out[i] = DecorateTool(tool, tool.Description()+note, tool.InputSchema())
		}
	}
	guidance := ""
	if has["report_finding"] || has["add_task_hint"] || has["add_hint"] {
		guidance = "\n\n**Traffic evidence handover (optional)**: automatic binding is by default done by the reporter agent after the finding is stored and before the report is written. The reporting agent should keep verification commands, key output, and any existing real traffic IDs with their roles in evidence, and include intent_id in the task so the reporter agent can trace them back; there is no need to search traffic just for binding. When Auto / Planner reports on the executor's behalf, do not drop references the executor already had. add_hint / add_task_hint can hand over via traffic_refs; explicit immediate binding via report_finding's traffic_refs / evidence_hint_id remains supported. For TCP or when no traffic was captured, register the finding normally — do not guess IDs and do not re-probe just to fill in traffic."
		if has["add_task_hint"] && !has["add_hint"] {
			guidance += "\nWhen a platform conversation has no task context, do not call report_finding directly; hand it over via add_task_hint to the task that already corresponds, let the task agent register it, and verify the result with list_task_findings."
		}
		if has["prove_goal"] || has["goal_met"] {
			guidance += "\nBefore judging a goal complete, first finish reporting/handing over the evidence at hand. Do not end the task or cancel the Worker merely because the textual finding is registered while evidence handover is unfinished; having no traffic does not require waiting or forcibly capturing packets."
		}
	}
	if has["update_finding_report"] && has["bind_finding_traffic"] && has["get_finding_traffic"] {
		guidance += "\n\n**Auto-binding traffic before reporting (enabled)**: you are responsible for verifying and binding traffic for the findings triggered this round, then writing the report. First obtain the explicit finding_id and finding_node_id from the report_finding return JSON or from get_task_node_detail / list_task_findings. Read the finding details, the execution records of the corresponding intents, and the existing evidence list; prefer the real IDs handed over by the reporter. If this round's verification is HTTP and the traffic tools are available, filter candidates with traffic_search, then use traffic_get to verify one by one that the request/response actually supports the finding; domain and time are only for filtering and do not prove attribution. Associate the confirmed evidence in reproduction order with bind_finding_traffic(finding_id, traffic_refs), choosing baseline / proof / verification / supporting and stating each reference's role. Operate only on this round's findings — do not create duplicate findings or re-probe the target. After binding succeeds, call get_finding_traffic again for the latest version, read the bodies you need, then pass the version actually read as evidence_version to update_finding_report (whose finding_id parameter still takes finding_node_id). Existing bindings need not be appended again. For TCP, uncaptured traffic, unavailable tools, or no exact match, skip auto-binding and write the report normally from textual/command evidence, stating the reason — never guess just to round out the traffic. If binding fails, do not claim success; keep the existing evidence and state in the report why nothing was bound."
	}
	if guidance != "" || has["get_finding_traffic"] || has["update_finding_report"] {
		guidance += findingIDGuidance
	}
	return out, guidance
}

func stripTrafficParameters(schema map[string]any) {
	props, _ := schema["properties"].(map[string]any)
	delete(props, "traffic_refs")
	delete(props, "evidence_hint_id")
	if required, ok := schema["required"].([]any); ok {
		kept := required[:0]
		for _, key := range required {
			if key != "traffic_refs" && key != "evidence_hint_id" {
				kept = append(kept, key)
			}
		}
		schema["required"] = kept
	}
	if hints, ok := props["hints"].(map[string]any); ok {
		if items, ok := hints["items"].(map[string]any); ok {
			stripTrafficParameters(items)
		}
	}
}

// HintTrafficSchema is shared by the task-local and cross-task hint tools.
func HintTrafficSchema() map[string]any {
	return map[string]any{"type": "array", "description": "Optional: traffic references already verified and matching the specific findings in this hint, order preserved; after handover report_finding can pass evidence_hint_id to carry these references.", "items": obj(map[string]any{"traffic_id": str("real traffic ID"), "role": str("baseline / proof / verification / supporting"), "note": str("which conclusion this traffic supports")}, "traffic_id")}
}

func (t *ToolSet) findingRefsFromHint(hintID int64, explicit []db.TrafficRef) ([]db.TrafficRef, error) {
	if hintID <= 0 {
		return db.NormalizeTrafficRefs(explicit)
	}
	n, err := t.ts.GetNode(hintID) // local store only: inherited hints cannot supply evidence
	if err != nil {
		return nil, err
	}
	if n == nil || n.Kind != db.KindHint {
		return nil, fmt.Errorf("evidence_hint_id=%d must be a hint node of this task (inherited hints cannot be used for binding directly)", hintID)
	}
	var payload struct {
		Refs []db.TrafficRef `json:"traffic_refs"`
	}
	if err := json.Unmarshal(n.Payload, &payload); err != nil {
		return nil, err
	}
	return db.NormalizeTrafficRefs(append(append([]db.TrafficRef{}, explicit...), payload.Refs...))
}
