"""activity - stream the recent activity log of an Artex task."""

from mythic_container.MythicCommandBase import PTTaskCreateTaskingMessageResponse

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
)


class ActivityArguments(ArtexArguments):
    def build_args(self):
        return [
            string_arg("task_id", "Artex task id.", required=True),
            number_arg("since", "Only return activity after this sequence number.", default=0),
            number_arg("limit", "Maximum number of items (default 100).", default=100),
            number_arg("intent", "Only return activity for this intent id."),
        ]


class Activity(ArtexCommand):
    cmd = "activity"
    help_cmd = "activity -task_id <id> [-since 0] [-limit 100] [-intent <id>]"
    description = (
        "Show recent Artex task activity (planner decisions, tool calls, results). "
        "Use -since with the returned cursor to poll for new entries."
    )
    argument_class = ActivityArguments

    async def create_go_tasking(self, taskData) -> PTTaskCreateTaskingMessageResponse:
        response = PTTaskCreateTaskingMessageResponse(
            TaskID=taskData.Task.ID, Success=True, Completed=True
        )
        args = taskData.args
        task_id = as_str(args.get_arg("task_id"))
        if not task_id:
            return await self.fail(taskData.Task.ID, response, "task_id is required")

        try:
            data = await get_client().activity(
                task_id=task_id,
                since=max(0, as_int(args.get_arg("since"))),
                limit=as_int(args.get_arg("limit"), 100) or 100,
                intent=as_int(args.get_arg("intent")),
            )
        except Exception as exc:  # noqa: BLE001
            return await self.fail(taskData.Task.ID, response, f"activity lookup failed: {exc}")

        if not isinstance(data, dict):
            await emit(taskData.Task.ID, json_text(data))
            response.DisplayParams = f"activity task {task_id}"
            return response

        items = data.get("items") or []
        cursor = data.get("cursor", 0)
        lines = [f"Activity for task {task_id}: {len(items)} item(s), next cursor {cursor}", ""]
        for item in items:
            seq = item.get("seq", "")
            ts = item.get("ts", "")
            worker = item.get("worker", "")
            kind = item.get("kind", "")
            tool = item.get("tool", "")
            summary = (item.get("summary") or "").replace("\n", " ")
            flag = "[error] " if item.get("is_error") else ""
            lines.append(f"#{seq} {ts} {worker}/{kind}" + (f" ({tool})" if tool else ""))
            lines.append(f"    {flag}{summary}")
        await emit(taskData.Task.ID, "\n".join(lines))
        response.DisplayParams = f"activity task {task_id} since {as_int(args.get_arg('since'))}"
        return response
