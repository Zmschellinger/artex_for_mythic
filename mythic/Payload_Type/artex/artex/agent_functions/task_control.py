"""task_control - pause or resume an Artex task."""

from mythic_container.MythicCommandBase import (
    CommandParameter,
    ParameterGroupInfo,
    ParameterType,
    PTTaskCreateTaskingMessageResponse,
)

from ..artex_client import get_client
from ._common import ArtexArguments, ArtexCommand, as_str, emit, json_text, string_arg


class TaskControlArguments(ArtexArguments):
    def build_args(self):
        return [
            string_arg("task_id", "Artex task id.", required=True),
            CommandParameter(
                name="action",
                type=ParameterType.ChooseOne,
                choices=["pause", "resume"],
                description="Control action to apply to the task.",
                default_value="pause",
                parameter_group_info=[ParameterGroupInfo(required=True)],
            ),
        ]


class TaskControl(ArtexCommand):
    cmd = "task_control"
    help_cmd = "task_control -task_id <id> -action pause|resume"
    description = "Pause or resume an Artex task."
    argument_class = TaskControlArguments

    async def create_go_tasking(self, taskData) -> PTTaskCreateTaskingMessageResponse:
        response = PTTaskCreateTaskingMessageResponse(
            TaskID=taskData.Task.ID, Success=True, Completed=True
        )
        args = taskData.args
        task_id = as_str(args.get_arg("task_id"))
        action = as_str(args.get_arg("action"), "pause").lower()
        if not task_id:
            return await self.fail(taskData.Task.ID, response, "task_id is required")
        if action not in {"pause", "resume"}:
            return await self.fail(
                taskData.Task.ID, response, "action must be 'pause' or 'resume'"
            )

        try:
            result = await get_client().control_task(task_id, action)
        except Exception as exc:  # noqa: BLE001
            return await self.fail(taskData.Task.ID, response, f"task control failed: {exc}")

        await emit(taskData.Task.ID, f"Task {task_id}: {action}\n\n{json_text(result)}")
        response.DisplayParams = f"{action} task {task_id}"
        return response
