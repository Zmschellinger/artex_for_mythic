"""task_new - create a new Artex task (exploration/engagement)."""

from mythic_container.MythicCommandBase import PTTaskCreateTaskingMessageResponse

from ..artex_client import get_client
from ._common import (
    ArtexArguments,
    ArtexCommand,
    as_int,
    as_str,
    emit,
    number_arg,
    string_arg,
)


class TaskNewArguments(ArtexArguments):
    def build_args(self):
        return [
            string_arg("description", "What this task should accomplish (required).", required=True),
            string_arg("name", "Optional short name for the task."),
            string_arg("goal", "Optional primary goal."),
            number_arg("category_id", "Optional task category id."),
            number_arg("llm_profile_id", "Optional LLM profile id."),
            number_arg("timeout_seconds", "Optional task timeout in seconds."),
            number_arg("plan_heartbeat_seconds", "Optional planner heartbeat interval in seconds."),
            string_arg("source_task_ids", "Optional comma-separated source task ids."),
            string_arg("company_ids", "Optional comma-separated company ids."),
        ]


def _split_ints(value: str) -> list[int]:
    out = []
    for part in (value or "").replace(";", ",").split(","):
        part = part.strip()
        if part.isdigit():
            out.append(int(part))
    return out


class TaskNew(ArtexCommand):
    cmd = "task_new"
    help_cmd = "task_new -description <text> [-name <name>] [-goal <text>]"
    description = (
        "Create a new Artex task. Returns the task id used by task_show, chat, "
        "task_control, goal_add, findings and report."
    )
    argument_class = TaskNewArguments

    async def create_go_tasking(self, taskData) -> PTTaskCreateTaskingMessageResponse:
        response = PTTaskCreateTaskingMessageResponse(
            TaskID=taskData.Task.ID, Success=True, Completed=True
        )
        args = taskData.args
        description = as_str(args.get_arg("description"))
        if not description:
            return await self.fail(taskData.Task.ID, response, "description is required")

        source_ids = []
        for part in (as_str(args.get_arg("source_task_ids")) or "").replace(";", ",").split(","):
            part = part.strip()
            if part:
                source_ids.append(part)

        try:
            created = await get_client().create_task(
                name=as_str(args.get_arg("name")),
                description=description,
                goal=as_str(args.get_arg("goal")),
                category_id=as_int(args.get_arg("category_id")),
                llm_profile_id=as_int(args.get_arg("llm_profile_id")),
                timeout_seconds=as_int(args.get_arg("timeout_seconds")),
                plan_heartbeat_seconds=as_int(args.get_arg("plan_heartbeat_seconds")),
                source_task_ids=source_ids or None,
                company_ids=_split_ints(as_str(args.get_arg("company_ids"))) or None,
            )
        except Exception as exc:  # noqa: BLE001
            return await self.fail(taskData.Task.ID, response, f"task creation failed: {exc}")

        created = created or {}
        lines = [
            "Task created",
            f"  id:          {created.get('id', '(unknown)')}",
            f"  name:        {created.get('name') or '(unnamed)'}",
            f"  status:      {created.get('status', '(unknown)')}",
            f"  goal:        {created.get('goal') or '(none)'}",
            f"  description: {created.get('description') or description}",
            f"  created_at:  {created.get('created_at') or '(unknown)'}",
            "",
            "Use task_show, activity, chat, goal_add, findings or report with "
            f"-task_id {created.get('id', '<id>')}.",
        ]
        await emit(taskData.Task.ID, "\n".join(lines))
        response.DisplayParams = f"create task: {description[:80]}"
        return response
