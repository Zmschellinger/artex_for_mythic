"""report - fetch the Markdown report for an Artex task."""

from mythic_container.MythicCommandBase import PTTaskCreateTaskingMessageResponse

from ..artex_client import get_client
from ._common import ArtexArguments, ArtexCommand, as_str, clip, emit, string_arg


class ReportArguments(ArtexArguments):
    def build_args(self):
        return [string_arg("task_id", "Artex task id.", required=True)]


class Report(ArtexCommand):
    cmd = "report"
    help_cmd = "report -task_id <id>"
    description = "Fetch the generated Markdown report for an Artex task."
    argument_class = ReportArguments

    async def create_go_tasking(self, taskData) -> PTTaskCreateTaskingMessageResponse:
        response = PTTaskCreateTaskingMessageResponse(
            TaskID=taskData.Task.ID, Success=True, Completed=True
        )
        task_id = as_str(taskData.args.get_arg("task_id"))
        if not task_id:
            return await self.fail(taskData.Task.ID, response, "task_id is required")

        try:
            report = await get_client().report(task_id)
        except Exception as exc:  # noqa: BLE001
            return await self.fail(taskData.Task.ID, response, f"report fetch failed: {exc}")

        text = report if isinstance(report, str) else str(report)
        if not text.strip():
            text = "(Artex returned an empty report)"
        await emit(taskData.Task.ID, clip(text))
        response.DisplayParams = f"report task {task_id}"
        return response
