"""assets - list discovered assets from Artex."""

from mythic_container.MythicCommandBase import (
    CommandParameter,
    ParameterType,
    PTTaskCreateTaskingMessageResponse,
)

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


class AssetsArguments(ArtexArguments):
    def build_args(self):
        return [
            CommandParameter(
                name="asset_type",
                type=ParameterType.ChooseOne,
                choices=["", "root_domain", "subdomain", "ip", "service", "endpoint"],
                description="Asset type to list. Defaults to root_domain globally.",
                default_value="",
            ),
            number_arg("task_id", "Only assets attributed to this task id."),
            number_arg("company_id", "Only assets in this company id."),
            string_arg("dsl", "Advanced Artex DSL search expression."),
            number_arg("limit", "Maximum assets to return (1-200).", default=50),
            number_arg("offset", "Offset into the result set.", default=0),
        ]


def _asset_label(asset: dict) -> str:
    return (
        asset.get("url")
        or asset.get("domain")
        or asset.get("ip")
        or asset.get("service_name")
        or asset.get("bundle_id")
        or f"(id {asset.get('id', '?')})"
    )


class Assets(ArtexCommand):
    cmd = "assets"
    help_cmd = "assets [-asset_type root_domain|subdomain|ip|service|endpoint] [-task_id <id>] [-dsl <expr>] [-limit 50]"
    description = "List Artex assets (domains, IPs, services, endpoints) with filters and paging."
    argument_class = AssetsArguments

    async def create_go_tasking(self, taskData) -> PTTaskCreateTaskingMessageResponse:
        response = PTTaskCreateTaskingMessageResponse(
            TaskID=taskData.Task.ID, Success=True, Completed=True
        )
        args = taskData.args
        try:
            data = await get_client().assets(
                asset_type=as_str(args.get_arg("asset_type")),
                task_id=as_int(args.get_arg("task_id")),
                company_id=as_int(args.get_arg("company_id")),
                dsl=as_str(args.get_arg("dsl")),
                limit=as_int(args.get_arg("limit"), 50) or 50,
                offset=max(0, as_int(args.get_arg("offset"))),
            )
        except Exception as exc:  # noqa: BLE001
            return await self.fail(taskData.Task.ID, response, f"asset lookup failed: {exc}")

        if not isinstance(data, dict):
            await emit(taskData.Task.ID, json_text(data))
            response.DisplayParams = "list assets"
            return response

        assets = data.get("assets") or []
        header = (
            f"Assets: {data.get('count', len(assets))} shown, "
            f"{data.get('total', len(assets))} total"
        )
        if not assets:
            await emit(taskData.Task.ID, header + "\n\nNo assets matched.")
            response.DisplayParams = "list assets"
            return response

        rows = []
        for asset in assets:
            rows.append(
                [
                    asset.get("id", ""),
                    asset.get("type", ""),
                    _asset_label(asset),
                    asset.get("ip", ""),
                    ",".join(str(x) for x in (asset.get("task_ids") or [])),
                ]
            )
        body = table(rows, ["id", "type", "asset", "ip", "task_ids"])
        await emit(taskData.Task.ID, f"{header}\n\n{body}")
        response.DisplayParams = f"assets type={as_str(args.get_arg('asset_type')) or 'root_domain'}"
        return response
