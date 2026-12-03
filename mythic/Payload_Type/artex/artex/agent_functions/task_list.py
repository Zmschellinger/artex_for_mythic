"""task_list - list Artex tasks."""

from mythic_container.MythicCommandBase import PTTaskCreateTaskingMessageResponse

from ..artex_client import get_client
from ._common import ArtexArguments, ArtexCommand, emit, table


class TaskListArguments(ArtexArguments):
    def build_args(self):
        return []


class TaskList(ArtexCommand):
    cmd = "task_list"
    help_cmd = "task_list"
    description = "List all Artex tasks with status, goals and finding counts."
    argument_class = TaskListArguments

    async def create_go_tasking(self, taskData) -> PTTaskCreateTaskingMessageResponse:
        response = PTTaskCreateTaskingMessageResponse(
            TaskID=taskData.Task.ID, Success=True, Completed=True
        )
        try:
            data = await get_client().list_tasks()
        except Exception as exc:  # noqa: BLE001
            return await self.fail(taskData.Task.ID, response, f"task list failed: {exc}")

        tasks = (data or {}).get("tasks") or []
        active = (data or {}).get("active") or "(none)"
        if not tasks:
            await emit(taskData.Task.ID, f"No Artex tasks found. Active task: {active}")
            response.DisplayParams = "list tasks"
            return response

        rows = []
        for task in tasks:
            findings = task.get("findings") or {}
            severity = ""
            if any(findings.get(k, 0) for k in ("critical", "high", "medium", "low")):
                severity = (
                    f"C{findings.get('critical', 0)} H{findings.get('high', 0)} "
                    f"M{findings.get('medium', 0)} L{findings.get('low', 0)}"
                )
            goals = f"{task.get('goals_met', 0)}/{task.get('goals_total', 0)}"
            rows.append(
                [
                    task.get("id", ""),
                    task.get("status", ""),
                    "yes" if task.get("paused") else "",
                    "yes" if task.get("queued") else "",
                    goals,
                    severity or "-",
                    task.get("name") or "(unnamed)",
                ]
            )

        body = table(
            rows,
            ["id", "status", "paused", "queued", "goals", "findings", "name"],
        )
        await emit(
            taskData.Task.ID,
            f"Active task: {active}\nTasks: {len(tasks)}\n\n{body}",
        )
        response.DisplayParams = "list tasks"
        return response
