"""Mythic payload type for Artex.

This is a *service* agent. Building it does not produce an implant; it creates a
virtual Mythic callback that represents a running Artex instance. Every command
is ``script_only`` and is executed inside this container against the Artex REST
API, with the results written back into the Mythic task.
"""

import pathlib

from mythic_container.PayloadBuilder import (
    AgentType,
    BuildParameter,
    BuildParameterType,
    BuildResponse,
    BuildStatus,
    PayloadType,
    SupportedOS,
)
from mythic_container.MythicRPC import *
from mythic_container.logging import logger

from ..artex_client import ArtexError, artex_base_url, get_client


class Artex(PayloadType):
    name = "artex"
    file_extension = ""
    author = "@artex"
    supported_os = [SupportedOS("Artex")]
    wrapper = False
    wrapped_payloads = []
    semver = "v0.1.0"
    description = (
        "Service agent that represents a running Artex instance as a Mythic "
        "callback. Commands call the Artex REST API and return the results as "
        "task output."
    )
    note = """
    This payload type connects Mythic to an existing Artex instance. It does
    not build or deliver an implant.

    Configure the connection on the *container* (not in build parameters) with
    these environment variables in the Mythic .env:

      ARTEX_URL=http://host.docker.internal:8787
      ARTEX_USERNAME=ARTEX
      ARTEX_PASSWORD=<admin password>

    Optional: ARTEX_TOKEN, ARTEX_VERIFY_TLS=false, ARTEX_TIMEOUT=60.
    """
    supports_dynamic_loading = False
    mythic_encrypts = True
    translation_container = None
    agent_type = AgentType.Service
    agent_path = pathlib.Path(".") / "artex"
    agent_icon_path = agent_path / "agent_functions" / "artex.svg"
    agent_code_path = agent_path / "agent_code"
    c2_profiles = []

    build_parameters = [
        BuildParameter(
            name="InstanceLabel",
            description="Label shown on the Mythic callback for this Artex instance.",
            parameter_type=BuildParameterType.String,
            default_value="Artex",
        ),
    ]

    async def build(self) -> BuildResponse:
        """Register the Artex instance as a Mythic callback."""
        label = (self.get_parameter("InstanceLabel") or "Artex").strip() or "Artex"
        base_url = artex_base_url()

        reachable = False
        detail = ""
        try:
            info = await get_client().ping()
            reachable = bool(info.get("health"))
            detail = f"reachable at {base_url}"
        except ArtexError as exc:
            detail = f"not reachable yet: {exc}"
        except Exception as exc:  # noqa: BLE001 - surface any connection problem
            detail = f"connection check failed: {exc}"

        if not reachable:
            logger.warning("Artex preflight check failed: %s", detail)

        create_callback = await SendMythicRPCCallbackCreate(
            MythicRPCCallbackCreateMessage(
                PayloadUUID=self.uuid,
                C2ProfileName="",
                User="Artex",
                Host=label,
                Domain=base_url,
                Ip="127.0.0.1",
                IntegrityLevel=3,
                Os="Linux",
                Architecture="service",
                ExtraInfo=detail,
            )
        )
        if not create_callback.Success:
            logger.error("Failed to create Artex callback: %s", create_callback.Error)
            return BuildResponse(
                status=BuildStatus.Error,
                build_message=f"Failed to register the Artex callback: {create_callback.Error}",
                build_stderr=create_callback.Error,
            )

        message = (
            f"Registered Artex service callback {create_callback.CallbackUUID}.\n"
            f"Artex URL: {base_url}\n"
            f"Connection: {detail}\n\n"
            "All artex_* commands run in this container and call the Artex REST API. "
            "Credentials are read from ARTEX_PASSWORD or ARTEX_TOKEN in the container "
            "environment; they are never stored in the payload."
        )
        if not reachable:
            message += (
                "\n\nWarning: the connection check failed. The callback was still "
                "created, but commands will fail until Artex is reachable from the "
                "container (check ARTEX_URL and that the port is published)."
            )

        return BuildResponse(
            status=BuildStatus.Success,
            payload=b"",
            build_message=message,
        )
