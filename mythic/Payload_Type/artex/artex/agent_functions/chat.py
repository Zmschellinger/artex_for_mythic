"""chat - send an operator instruction to an Artex task."""

from mythic_container.MythicCommandBase import PTTaskCreateTaskingMessageResponse

from ..artex_client import get_client
from ._common import ArtexArguments, ArtexCommand, as_str, emit, json_text, string_arg


class ChatArguments(ArtexArguments):
    def build_args(self):
        return [
            string_arg("task_id", "Artex task id to talk to.", required=True),
            string_arg("message", "Operator instruction sent to the task.", required=True),
        ]


class Chat(ArtexCommand):
    cmd = "chat"
    help_cmd = "chat -task_id <id> -message <text>"
    description = (
        "Send an instruction to an Artex task. In LLM mode Artex accepts the "
        "message asynchronously; follow up with the activity command to watch "
        "progress."
    )
    argument_class = ChatArguments

    async def create_go_tasking(self, taskData) -> PTTaskCreateTaskingMessageResponse:
        response = PTTaskCreateTaskingMessageResponse(
            TaskID=taskData.Task.ID, Success=True, Completed=True
        )
        args = taskData.args
        task_id = as_str(args.get_arg("task_id"))
        message = as_str(args.get_arg("message"))
        if not task_id or not message:
            return await self.fail(
                taskData.Task.ID, response, "task_id and message are both required"
            )

        try:
            result = await get_client().chat(task_id, message)
        except Exception as exc:  # noqa: BLE001
            return await self.fail(taskData.Task.ID, response, f"chat failed: {exc}")

        result = result or {}
        mode = result.get("mode", "(unknown)")
        if result.get("reply"):
            lines = [f"Artex reply ({mode}):", "", str(result.get("reply"))]
        elif result.get("status") == "accepted":
            lines = [
                f"Message accepted by Artex ({mode}).",
                "It is being processed asynchronously.",
                f"Follow progress with: activity -task_id {task_id} -since 0",
                f"Inspect state with:    task_show -task_id {task_id}",
            ]
        else:
            lines = ["Artex response:", json_text(result)]
        await emit(taskData.Task.ID, "\n".join(lines))
        response.DisplayParams = f"chat -> task {task_id}"
        return response
