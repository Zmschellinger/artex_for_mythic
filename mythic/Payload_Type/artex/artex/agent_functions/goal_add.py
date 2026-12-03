"""goal_add - add a goal to an Artex task."""

from mythic_container.MythicCommandBase import PTTaskCreateTaskingMessageResponse

from ..artex_client import get_client
from ._common import ArtexArguments, ArtexCommand, as_str, emit, json_text, string_arg


class GoalAddArguments(ArtexArguments):
    def build_args(self):
        return [
            string_arg("task_id", "Artex task id.", required=True),
            string_arg("text", "Goal text.", required=True),
            string_arg("vulnclass", "Optional vulnerability class the goal targets."),
        ]


class GoalAdd(ArtexCommand):
    cmd = "goal_add"
    help_cmd = "goal_add -task_id <id> -text <goal> [-vulnclass <class>]"
    description = "Add a goal to an existing Artex task."
    argument_class = GoalAddArguments

    async def create_go_tasking(self, taskData) -> PTTaskCreateTaskingMessageResponse:
        response = PTTaskCreateTaskingMessageResponse(
            TaskID=taskData.Task.ID, Success=True, Completed=True
        )
        args = taskData.args
        task_id = as_str(args.get_arg("task_id"))
        text = as_str(args.get_arg("text"))
        if not task_id or not text:
            return await self.fail(
                taskData.Task.ID, response, "task_id and text are both required"
            )

        try:
            goal = await get_client().add_goal(
                task_id, text, as_str(args.get_arg("vulnclass"))
            )
        except Exception as exc:  # noqa: BLE001
            return await self.fail(taskData.Task.ID, response, f"goal add failed: {exc}")

        goal = goal or {}
        lines = [
            "Goal added",
            f"  id:        {goal.get('id', '(unknown)')}",
            f"  state:     {goal.get('state', '(unknown)')}",
            f"  vulnclass: {goal.get('vulnclass') or '(none)'}",
            f"  text:      {goal.get('text', text)}",
        ]
        if not goal:
            lines = ["Goal added.", json_text(goal)]
        await emit(taskData.Task.ID, "\n".join(lines))
        response.DisplayParams = f"add goal to task {task_id}"
        return response
