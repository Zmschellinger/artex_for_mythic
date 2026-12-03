"""task_show - show the details of a single Artex task."""

from mythic_container.MythicCommandBase import PTTaskCreateTaskingMessageResponse

from ..artex_client import get_client
from ._common import (
    ArtexArguments,
    ArtexCommand,
    as_str,
    bool_arg,
    emit,
    json_text,
    string_arg,
)


class TaskShowArguments(ArtexArguments):
    def build_args(self):
        return [
            string_arg("task_id", "Artex task id.", required=True),
            bool_arg("raw", "Print the raw TaskDTO JSON instead of a summary."),
        ]


class TaskShow(ArtexCommand):
    cmd = "task_show"
    help_cmd = "task_show -task_id <id> [-raw true]"
    description = "Show the status, goal, token usage and finding counts for one Artex task."
    argument_class = TaskShowArguments

    async def create_go_tasking(self, taskData) -> PTTaskCreateTaskingMessageResponse:
        response = PTTaskCreateTaskingMessageResponse(
            TaskID=taskData.Task.ID, Success=True, Completed=True
        )
        args = taskData.args
        task_id = as_str(args.get_arg("task_id"))
        if not task_id:
            return await self.fail(taskData.Task.ID, response, "task_id is required")

        try:
            task = await get_client().get_task(task_id)
        except Exception as exc:  # noqa: BLE001
            return await self.fail(taskData.Task.ID, response, f"task lookup failed: {exc}")

        if as_str(args.get_arg("raw")).lower() in {"1", "true", "yes"}:
            await emit(taskData.Task.ID, json_text(task))
            response.DisplayParams = f"task {task_id} (raw)"
            return response

        findings = task.get("findings") or {}
        tokens = task.get("tokens") or {}
        lines = [
            f"Task {task.get('id', task_id)}",
            f"  name:          {task.get('name') or '(unnamed)'}",
            f"  status:        {task.get('status', '(unknown)')}",
            f"  paused:        {task.get('paused', False)}",
            f"  queued:        {task.get('queued', False)}",
            f"  goal:          {task.get('goal') or '(none)'}",
            f"  description:   {task.get('description') or '(none)'}",
            f"  category:      {task.get('category_name') or task.get('category_id') or '(none)'}",
            f"  created:       {task.get('created_at') or '(unknown)'}",
            f"  completed:     {task.get('completed_at') or '(not completed)'}",
            f"  last activity: {task.get('last_activity_unix') or 0}",
            f"  goals:         {task.get('goals_met', 0)}/{task.get('goals_total', 0)} met",
            f"  in flight:     {task.get('in_flight', 0)}",
            (
                "  findings:      "
                f"critical={findings.get('critical', 0)} high={findings.get('high', 0)} "
                f"medium={findings.get('medium', 0)} low={findings.get('low', 0)}"
            ),
            (
                "  tokens:        "
                f"in={tokens.get('input_tokens', 0)} out={tokens.get('output_tokens', 0)} "
                f"cache_read={tokens.get('cache_read_tokens', 0)} "
                f"cache_write={tokens.get('cache_write_tokens', 0)}"
            ),
            f"  exploration:   {task.get('exploration_id', '(unknown)')}",
        ]
        await emit(taskData.Task.ID, "\n".join(lines))
        response.DisplayParams = f"task {task_id}"
        return response
