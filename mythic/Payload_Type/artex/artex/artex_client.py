"""Minimal async client for the Artex REST API.

The Mythic container is a *service agent*: it does not ship an implant. Every
command is script-only and calls the Artex API over HTTP, then writes the
result back into the Mythic task via RPC.
"""

from __future__ import annotations

import asyncio
import json
import os
from typing import Any

import aiohttp

DEFAULT_ARTEX_URL = "http://host.docker.internal:8787"


def _env_bool(name: str, default: bool) -> bool:
    raw = os.getenv(name)
    if raw is None or raw.strip() == "":
        return default
    return raw.strip().lower() in {"1", "true", "yes", "y", "on"}


def _env_float(name: str, default: float) -> float:
    raw = os.getenv(name)
    if raw is None or raw.strip() == "":
        return default
    try:
        return float(raw)
    except ValueError:
        return default


def artex_base_url() -> str:
    """Return the configured Artex base URL without a trailing slash."""
    return (os.getenv("ARTEX_URL") or DEFAULT_ARTEX_URL).rstrip("/")


class ArtexError(RuntimeError):
    """An Artex request failed (network, auth, or HTTP error)."""

    def __init__(self, message: str, status: int | None = None, body: str | None = None):
        super().__init__(message)
        self.status = status
        self.body = body or ""

    def __str__(self) -> str:
        base = super().__str__()
        if self.body:
            return f"{base}: {self.body}"
        return base


def _clean_params(params: dict[str, Any] | None) -> dict[str, Any]:
    out: dict[str, Any] = {}
    for key, value in (params or {}).items():
        if value is None:
            continue
        if isinstance(value, bool):
            out[key] = "true" if value else "false"
        elif isinstance(value, str):
            if value != "":
                out[key] = value
        else:
            out[key] = value
    return out


class ArtexClient:
    """A small, process-wide client with lazy login and token caching.

    Configuration comes from the container environment, never from payload
    build parameters:

    * ``ARTEX_URL``          default ``http://host.docker.internal:8787``
    * ``ARTEX_USERNAME``     default ``ARTEX``
    * ``ARTEX_PASSWORD``     admin password (or use ``ARTEX_TOKEN``)
    * ``ARTEX_TOKEN``        optional pre-issued JWT
    * ``ARTEX_VERIFY_TLS``   default ``true``; set ``false`` for a self-signed cert
    * ``ARTEX_TIMEOUT``      request timeout in seconds, default ``60``
    """

    def __init__(
        self,
        base_url: str | None = None,
        username: str | None = None,
        password: str | None = None,
        token: str | None = None,
        verify_tls: bool | None = None,
        timeout: float | None = None,
    ) -> None:
        self.base_url = (base_url or artex_base_url()).rstrip("/")
        self.username = username or os.getenv("ARTEX_USERNAME") or "ARTEX"
        self.password = password if password is not None else (os.getenv("ARTEX_PASSWORD") or "")
        self._token = token if token is not None else (os.getenv("ARTEX_TOKEN") or "")
        self.verify_tls = _env_bool("ARTEX_VERIFY_TLS", True) if verify_tls is None else verify_tls
        self.timeout = _env_float("ARTEX_TIMEOUT", 60.0) if timeout is None else timeout
        self._session: aiohttp.ClientSession | None = None
        self._login_lock = asyncio.Lock()

    # ------------------------------------------------------------------ HTTP
    def _url(self, path: str) -> str:
        if not path.startswith("/"):
            path = "/" + path
        return self.base_url + path

    async def _get_session(self) -> aiohttp.ClientSession:
        if self._session is None or self._session.closed:
            connector = aiohttp.TCPConnector(ssl=self.verify_tls)
            self._session = aiohttp.ClientSession(
                connector=connector,
                timeout=aiohttp.ClientTimeout(total=self.timeout),
            )
        return self._session

    async def close(self) -> None:
        if self._session is not None and not self._session.closed:
            await self._session.close()

    async def _login_unlocked(self) -> None:
        if not self.password:
            raise ArtexError(
                "Artex authentication is not configured: set ARTEX_PASSWORD "
                "(or ARTEX_TOKEN) in the Mythic .env for the artex container"
            )
        session = await self._get_session()
        async with session.post(
            self._url("/api/auth/login"),
            json={"username": self.username, "password": self.password},
        ) as resp:
            text = await resp.text()
            if resp.status != 200:
                raise ArtexError(
                    f"login failed with HTTP {resp.status}",
                    status=resp.status,
                    body=text[:1000],
                )
            try:
                payload = json.loads(text)
            except json.JSONDecodeError as exc:
                raise ArtexError("login returned non-JSON data", status=resp.status, body=text[:500]) from exc
            token = payload.get("token")
            if not token:
                raise ArtexError("login response did not include a token", status=resp.status, body=text[:500])
            self._token = token

    async def _request(
        self,
        method: str,
        path: str,
        *,
        params: dict[str, Any] | None = None,
        body: dict[str, Any] | None = None,
        auth: bool = True,
        raw: bool = False,
    ) -> Any:
        if auth and not self._token:
            async with self._login_lock:
                if not self._token:
                    await self._login_unlocked()

        session = await self._get_session()
        url = self._url(path)

        for attempt in range(2):
            headers = {}
            if auth and self._token:
                headers["Authorization"] = f"Bearer {self._token}"
            async with session.request(
                method,
                url,
                params=_clean_params(params),
                json=body,
                headers=headers,
            ) as resp:
                text = await resp.text()
                if resp.status == 401 and auth and self.password and attempt == 0:
                    # Token expired or was revoked: log in again and retry once.
                    async with self._login_lock:
                        await self._login_unlocked()
                    continue
                if resp.status < 200 or resp.status >= 300:
                    raise ArtexError(
                        f"{method} {path} returned HTTP {resp.status}",
                        status=resp.status,
                        body=text[:1500],
                    )
                if raw:
                    return text
                if not text:
                    return None
                try:
                    return json.loads(text)
                except json.JSONDecodeError:
                    return text

        raise ArtexError(f"{method} {path} failed after re-authentication")

    # --------------------------------------------------------------- methods
    async def ping(self) -> dict[str, Any]:
        health = await self._request("GET", "/api/health", auth=False)
        auth_status = await self._request("GET", "/api/auth/status", auth=False)
        tasks = await self._request("GET", "/api/tasks")
        task_list = (tasks or {}).get("tasks") or []
        return {
            "base_url": self.base_url,
            "health": health,
            "auth_status": auth_status,
            "active": (tasks or {}).get("active") or "",
            "task_count": len(task_list),
        }

    async def create_task(
        self,
        *,
        name: str = "",
        description: str = "",
        goal: str = "",
        category_id: int = 0,
        llm_profile_id: int = 0,
        timeout_seconds: int = 0,
        plan_heartbeat_seconds: int = 0,
        seed_first_intent: bool | None = None,
        coverage_enabled: bool | None = None,
        source_task_ids: list[str] | None = None,
        company_ids: list[int] | None = None,
    ) -> dict[str, Any]:
        payload: dict[str, Any] = {
            "description": description.strip() or "Untitled task",
            "goal": goal.strip(),
        }
        if name.strip():
            payload["name"] = name.strip()
        if category_id > 0:
            payload["category_id"] = category_id
        if llm_profile_id > 0:
            payload["llm_profile_id"] = llm_profile_id
        if timeout_seconds > 0:
            payload["timeout_seconds"] = timeout_seconds
        if plan_heartbeat_seconds > 0:
            payload["plan_heartbeat_seconds"] = plan_heartbeat_seconds
        if seed_first_intent is not None:
            payload["seed_first_intent"] = seed_first_intent
        if coverage_enabled is not None:
            payload["coverage_enabled"] = coverage_enabled
        if source_task_ids:
            payload["source_task_ids"] = source_task_ids
        if company_ids:
            payload["company_ids"] = company_ids
        return await self._request("POST", "/api/tasks", body=payload)

    async def list_tasks(self) -> dict[str, Any]:
        return await self._request("GET", "/api/tasks")

    async def get_task(self, task_id: str) -> dict[str, Any]:
        return await self._request("GET", f"/api/tasks/{task_id}")

    async def control_task(self, task_id: str, action: str) -> dict[str, Any]:
        return await self._request(
            "POST",
            f"/api/tasks/{task_id}/control",
            body={"action": action},
        )

    async def chat(self, task_id: str, message: str) -> dict[str, Any]:
        return await self._request(
            "POST",
            "/api/chat",
            params={"task": task_id},
            body={"message": message},
        )

    async def findings(
        self,
        *,
        task_id: str = "",
        severity: str = "",
        status: str = "",
        vulnclass: str = "",
        query: str = "",
        page: int = 1,
        limit: int = 20,
    ) -> Any:
        params: dict[str, Any] = {}
        if task_id:
            # The task-scoped branch returns the task's findings as a bare array.
            params["task"] = task_id
        else:
            params.update(
                {
                    "severity": severity,
                    "status": status,
                    "vulnclass": vulnclass,
                    "q": query,
                    "page": page,
                    "limit": limit,
                }
            )
        return await self._request("GET", "/api/exploration/findings", params=params)

    async def assets(
        self,
        *,
        asset_type: str = "",
        task_id: int = 0,
        company_id: int = 0,
        dsl: str = "",
        limit: int = 50,
        offset: int = 0,
    ) -> dict[str, Any]:
        return await self._request(
            "GET",
            "/api/assets",
            params={
                "type": asset_type,
                "task_id": task_id if task_id > 0 else None,
                "company_id": company_id if company_id > 0 else None,
                "dsl": dsl,
                "limit": limit,
                "offset": offset,
            },
        )

    async def traffic(
        self,
        *,
        host: str = "",
        method: str = "",
        query: str = "",
        path: str = "",
        status: str = "",
        body_filter: str = "",
        resp_min: int = -1,
        resp_max: int = -1,
        sort: str = "",
        order: str = "",
        page: int = 0,
        size: int = 100,
    ) -> dict[str, Any]:
        return await self._request(
            "GET",
            "/api/traffic",
            params={
                "host": host,
                "method": method,
                "q": query,
                "path": path,
                "status": status,
                "body": body_filter,
                "resp_min": resp_min if resp_min >= 0 else None,
                "resp_max": resp_max if resp_max >= 0 else None,
                "sort": sort,
                "order": order,
                "page": page,
                "size": size,
            },
        )

    async def report(self, task_id: str) -> str:
        return await self._request("GET", "/api/report", params={"task": task_id}, raw=True)

    async def activity(
        self,
        *,
        task_id: str,
        since: int = 0,
        limit: int = 50,
        intent: int = 0,
    ) -> dict[str, Any]:
        return await self._request(
            "GET",
            "/api/exploration/activity",
            params={
                "task": task_id,
                "since": since,
                "limit": limit,
                "intent": intent if intent > 0 else None,
            },
        )

    async def add_goal(self, task_id: str, text: str, vulnclass: str = "") -> dict[str, Any]:
        payload: dict[str, Any] = {"text": text}
        if vulnclass:
            payload["vulnclass"] = vulnclass
        return await self._request("POST", f"/api/tasks/{task_id}/goals", body=payload)


_client: ArtexClient | None = None


def get_client() -> ArtexClient:
    """Return the process-wide client (created from env on first use)."""
    global _client
    if _client is None:
        _client = ArtexClient()
    return _client
