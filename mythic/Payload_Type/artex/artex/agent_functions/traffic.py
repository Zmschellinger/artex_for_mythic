"""traffic - list captured HTTP traffic from Artex."""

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
    table,
)


class TrafficArguments(ArtexArguments):
    def build_args(self):
        return [
            string_arg("host", "Filter by host."),
            string_arg("method", "Filter by HTTP method (GET, POST, ...)."),
            string_arg("query", "Filter by URL/query text."),
            string_arg("path", "Filter by URL path."),
            string_arg("status", "Filter by response status (e.g. 200 or 2xx)."),
            string_arg("body_filter", "Filter by response body text."),
            number_arg("resp_min", "Minimum response length."),
            number_arg("resp_max", "Maximum response length."),
            string_arg("sort", "Sort field (e.g. ts, status, resp_len)."),
            string_arg("order", "Sort order (asc or desc)."),
            number_arg("page", "Page number (starts at 0).", default=0),
            number_arg("size", "Page size.", default=50),
        ]


class Traffic(ArtexCommand):
    cmd = "traffic"
    help_cmd = "traffic [-host example.com] [-method GET] [-status 200] [-path /api] [-size 50]"
    description = "List HTTP exchanges captured by the Artex traffic proxy, with filters."
    argument_class = TrafficArguments

    async def create_go_tasking(self, taskData) -> PTTaskCreateTaskingMessageResponse:
        response = PTTaskCreateTaskingMessageResponse(
            TaskID=taskData.Task.ID, Success=True, Completed=True
        )
        args = taskData.args
        try:
            data = await get_client().traffic(
                host=as_str(args.get_arg("host")),
                method=as_str(args.get_arg("method")),
                query=as_str(args.get_arg("query")),
                path=as_str(args.get_arg("path")),
                status=as_str(args.get_arg("status")),
                body_filter=as_str(args.get_arg("body_filter")),
                resp_min=as_int(args.get_arg("resp_min"), -1),
                resp_max=as_int(args.get_arg("resp_max"), -1),
                sort=as_str(args.get_arg("sort")),
                order=as_str(args.get_arg("order")),
                page=max(0, as_int(args.get_arg("page"))),
                size=as_int(args.get_arg("size"), 50) or 50,
            )
        except Exception as exc:  # noqa: BLE001
            return await self.fail(taskData.Task.ID, response, f"traffic lookup failed: {exc}")

        if not isinstance(data, dict):
            await emit(taskData.Task.ID, json_text(data))
            response.DisplayParams = "list traffic"
            return response

        if not data.get("enabled", True):
            await emit(
                taskData.Task.ID,
                "Artex traffic capture is disabled. Enable the traffic proxy in Artex "
                "before listing exchanges.",
            )
            response.DisplayParams = "list traffic"
            return response

        exchanges = data.get("exchanges") or []
        header = (
            f"Traffic: {data.get('count', len(exchanges))} shown, "
            f"{data.get('total', len(exchanges))} total "
            f"(page {data.get('page', 0)}, size {data.get('size', len(exchanges))})\n"
            f"Proxy: {data.get('proxy') or '(unknown)'}"
        )
        if not exchanges:
            await emit(taskData.Task.ID, header + "\n\nNo exchanges matched.")
            response.DisplayParams = "list traffic"
            return response

        rows = []
        for ex in exchanges:
            rows.append(
                [
                    ex.get("ts", ""),
                    ex.get("method", ""),
                    ex.get("status", ""),
                    ex.get("host", ""),
                    (ex.get("url") or "")[:90],
                    ex.get("resp_len", ""),
                ]
            )
        body = table(rows, ["ts", "method", "status", "host", "url", "resp_len"])
        await emit(taskData.Task.ID, f"{header}\n\n{body}")
        response.DisplayParams = "traffic query"
        return response
