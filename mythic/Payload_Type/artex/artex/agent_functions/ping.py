"""artex_ping - verify connectivity and authentication to Artex."""

from mythic_container.MythicCommandBase import PTTaskCreateTaskingMessageResponse

from ..artex_client import get_client
from ._common import ArtexArguments, ArtexCommand, emit


class ArtexPingArguments(ArtexArguments):
    def build_args(self):
        return []


class ArtexPing(ArtexCommand):
    cmd = "artex_ping"
    help_cmd = "artex_ping"
    description = (
        "Check that the Artex API is reachable from this container and that the "
        "configured credentials authenticate. Also reports the number of tasks."
    )
    argument_class = ArtexPingArguments

    async def create_go_tasking(self, taskData) -> PTTaskCreateTaskingMessageResponse:
        response = PTTaskCreateTaskingMessageResponse(
            TaskID=taskData.Task.ID, Success=True, Completed=True
        )
        try:
            info = await get_client().ping()
        except Exception as exc:  # noqa: BLE001
            return await self.fail(taskData.Task.ID, response, f"Artex ping failed: {exc}")

        health = info.get("health") or {}
        auth = info.get("auth_status") or {}
        lines = [
            "Artex connectivity",
            f"  URL:        {info.get('base_url')}",
            f"  Healthy:    {health.get('ok', health.get('status', 'unknown'))}",
            f"  Version:    {health.get('version', '(unknown)')}",
            f"  Auth OK:    {auth.get('initialized', auth.get('ready', 'unknown'))}",
            f"  Tasks:      {info.get('task_count', 0)}",
            f"  Active:     {info.get('active') or '(none)'}",
        ]
        await emit(taskData.Task.ID, "\n".join(lines))
        response.DisplayParams = "connectivity check"
        return response
