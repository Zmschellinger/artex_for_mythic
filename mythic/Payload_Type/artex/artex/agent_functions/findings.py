"""findings - list findings from Artex."""

from mythic_container.MythicCommandBase import (
    CommandParameter,
    ParameterType,
    PTTaskCreateTaskingMessageResponse,
)

from ..artex_client import get_client
from ._common import (
    ArtexArguments,
    ArtexCommand,
    as_int,
    as_str,
    emit,
    json_text,
    number_arg,
    string_arg,
    table,
)


class FindingsArguments(ArtexArguments):
    def build_args(self):
        return [
            string_arg(
                "task_id",
                "Optional Artex task id. When set, returns that task's findings.",
            ),
            CommandParameter(
                name="severity",
                type=ParameterType.ChooseOne,
                choices=["", "critical", "high", "medium", "low"],
                description="Global view: filter by severity.",
                default_value="",
            ),
            string_arg("status", "Global view: filter by finding status."),
            string_arg("vulnclass", "Global view: filter by vulnerability class."),
            string_arg("query", "Global view: free-text search."),
            number_arg("page", "Global view: page number (starts at 1).", default=1),
            number_arg("limit", "Global view: page size.", default=25),
        ]


class Findings(ArtexCommand):
    cmd = "findings"
    help_cmd = "findings [-task_id <id>] [-severity high] [-status confirmed] [-vulnclass xss] [-query text]"
    description = "List Artex findings, either for one task or across the whole installation."
    argument_class = FindingsArguments

    async def create_go_tasking(self, taskData) -> PTTaskCreateTaskingMessageResponse:
        response = PTTaskCreateTaskingMessageResponse(
            TaskID=taskData.Task.ID, Success=True, Completed=True
        )
        args = taskData.args
        task_id = as_str(args.get_arg("task_id"))
        try:
            data = await get_client().findings(
                task_id=task_id,
                severity=as_str(args.get_arg("severity")),
                status=as_str(args.get_arg("status")),
                vulnclass=as_str(args.get_arg("vulnclass")),
                query=as_str(args.get_arg("query")),
                page=as_int(args.get_arg("page"), 1) or 1,
                limit=as_int(args.get_arg("limit"), 25) or 25,
            )
        except Exception as exc:  # noqa: BLE001
            return await self.fail(taskData.Task.ID, response, f"findings lookup failed: {exc}")

        if isinstance(data, list):
            items = data
            header = f"Findings for task {task_id}: {len(items)}"
        elif isinstance(data, dict):
            items = data.get("items") or []
            header = (
                f"Findings: {len(items)} shown, {data.get('total', len(items))} total "
                f"(page {data.get('page', 1)}, size {data.get('page_size', len(items))})"
            )
        else:
            await emit(taskData.Task.ID, json_text(data))
            response.DisplayParams = "list findings"
            return response

        if not items:
            await emit(taskData.Task.ID, header + "\n\nNo findings.")
            response.DisplayParams = "list findings"
            return response

        rows = []
        for item in items:
            rows.append(
                [
                    item.get("id", ""),
                    item.get("severity", ""),
                    item.get("status", ""),
                    item.get("vulnclass", ""),
                    (item.get("name") or "")[:40],
                    (item.get("summary") or "").replace("\n", " ")[:70],
                ]
            )
        body = table(rows, ["id", "severity", "status", "vulnclass", "name", "summary"])
        await emit(taskData.Task.ID, f"{header}\n\n{body}")
        response.DisplayParams = f"findings task={task_id or 'global'}"
        return response
