from __future__ import annotations

import json
import logging
import re
from typing import Any

from cryptography.exceptions import InvalidSignature
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PublicKey
from fastapi import APIRouter, BackgroundTasks, Request

from linkhop.errors import AppError, SourceNotFoundError
from linkhop.models.api import ConvertResponse
from linkhop.routes.convert import convert as convert_view
from linkhop.routes.services import service_name
from linkhop.short_links import is_short_link
from linkhop.url_parser import UnsupportedUrlError, parse, parse_identifier

router = APIRouter(prefix="/api/v1/discord", tags=["discord"])
log = logging.getLogger(__name__)

_API = "https://discord.com/api/v10"
_PING, _APPLICATION_COMMAND = 1, 2
_PONG, _DEFERRED_MESSAGE = 1, 5
_MESSAGE_COMMAND = 3
_GUILD_INSTALL, _USER_INSTALL = 0, 1
_IN_GUILD, _IN_BOT_DM, _IN_PRIVATE_CHANNEL = 0, 1, 2
_EVERYWHERE = {
    "integration_types": [_GUILD_INSTALL, _USER_INSTALL],
    "contexts": [_IN_GUILD, _IN_BOT_DM, _IN_PRIVATE_CHANNEL],
}
_ACCENT = 0x89B4FA
_LINK = re.compile(r"(?:https?://|spotify:)\S+")
_TRAILING_PUNCT = ">).,!?\"'"
_SEARCHABLE = ("deezer", "apple_music")

_TEXTS = {
    "de": {
        "no_link": "In dieser Nachricht steht kein Musik-Link.",
        "unsupported": "linkhop kennt diesen Link nicht.",
        "not_found": "Zu diesem Link wurde nichts gefunden.",
        "failed": "Die Konvertierung ist fehlgeschlagen.",
        "share_button": "Alle Dienste",
    },
    "en": {
        "no_link": "There is no music link in this message.",
        "unsupported": "linkhop does not know this link.",
        "not_found": "Nothing was found for this link.",
        "failed": "The conversion failed.",
        "share_button": "All services",
    },
}

COMMANDS: list[dict[str, Any]] = [
    {
        "type": 1,
        "name": "linkhop",
        "description": "Find a music link or search query on the other streaming services",
        "description_localizations": {
            "de": "Einen Musik-Link oder Suchbegriff bei den anderen Diensten finden"
        },
        "options": [{
            "type": 3, "name": "link", "required": True,
            "description": "Music link, ISRC/UPC, or search query",
            "description_localizations": {
                "de": "Musik-Link, ISRC/UPC oder Suchbegriff"
            },
        }],
        **_EVERYWHERE,
    },
    {"type": _MESSAGE_COMMAND, "name": "linkhop", **_EVERYWHERE},
]


def _verify(public_key_hex: str, signature_hex: str, timestamp: str, body: bytes) -> bool:
    try:
        key = Ed25519PublicKey.from_public_bytes(bytes.fromhex(public_key_hex))
        key.verify(bytes.fromhex(signature_hex), timestamp.encode() + body)
    except (InvalidSignature, ValueError):
        return False
    return True


def _is_music_link(url: str) -> bool:
    if is_short_link(url) or parse_identifier(url) is not None:
        return True
    try:
        parse(url)
    except UnsupportedUrlError:
        return False
    return True


def _looks_like_url(text: str) -> bool:
    return text.startswith(("http://", "https://", "spotify:"))


def _link_of(data: dict[str, Any]) -> str | None:
    if data.get("type") == _MESSAGE_COMMAND:
        message = data.get("resolved", {}).get("messages", {}).get(data.get("target_id"), {})
        for found in _LINK.finditer(message.get("content", "")):
            candidate = found.group(0).rstrip(_TRAILING_PUNCT)
            if _is_music_link(candidate):
                return candidate
        return None
    options = data.get("options") or []
    return options[0].get("value") if options else None


def _embed(conversion: ConvertResponse) -> dict[str, Any]:
    source = conversion.source
    lines = [f"[{service_name(source.service)}]({source.url})"]
    for sid, target in conversion.targets.items():
        if target.status in {"ok", "ok_low"} and target.url:
            hint = " (~)" if target.status == "ok_low" else ""
            lines.append(f"[{service_name(sid)}]({target.url}){hint}")
    embed: dict[str, Any] = {
        "title": " · ".join(filter(None, [source.title, ", ".join(source.artists)])),
        "url": conversion.share.url if conversion.share else source.url,
        "description": "\n".join(lines),
        "color": _ACCENT,
    }
    if source.artwork:
        embed["thumbnail"] = {"url": source.artwork}
    return embed


def _components(conversion: ConvertResponse, share_label: str) -> list[dict[str, Any]]:
    buttons: list[dict[str, Any]] = [
        {
            "type": 2,
            "style": 5,
            "label": service_name(conversion.source.service),
            "url": conversion.source.url,
        }
    ]
    for sid, target in conversion.targets.items():
        if target.status in {"ok", "ok_low"} and target.url:
            label = f"{service_name(sid)} (~)" if target.status == "ok_low" else service_name(sid)
            buttons.append({"type": 2, "style": 5, "label": label[:80], "url": target.url})
    if conversion.share is not None:
        buttons.append({"type": 2, "style": 5, "label": share_label, "url": conversion.share.url})

    rows: list[dict[str, Any]] = []
    for i in range(0, min(len(buttons), 25), 5):
        rows.append({"type": 1, "components": buttons[i : i + 5]})
    return rows


async def _resolve_query(request: Request, query: str) -> str:
    adapters = request.app.state.adapters
    for sid in _SEARCHABLE:
        adapter = adapters.get(sid)
        if adapter is not None and hasattr(adapter, "text_search"):
            hits = await adapter.text_search(query)
            if hits:
                return hits[0].url
    raise SourceNotFoundError(f"no search match for query: {query}")


async def _answer(request: Request, payload: dict[str, Any]) -> None:
    texts = _TEXTS["de" if payload.get("locale", "").startswith("de") else "en"]
    data = payload.get("data", {})
    cmd_kind = "message" if data.get("type") == _MESSAGE_COMMAND else "slash"
    metrics = getattr(request.app.state, "metrics", None)
    raw = _link_of(data)
    message: dict[str, Any]
    status = "ok"
    if raw is None or not raw.strip():
        message = {"content": texts["no_link"]}
        status = "no_link"
    else:
        value = raw.strip()
        try:
            if _looks_like_url(value) or _is_music_link(value):
                target_url = value
            else:
                target_url = await _resolve_query(request, value)
            conversion = await convert_view(request, url=target_url, targets=None, share=True)
            message = {
                "embeds": [_embed(conversion)],
                "components": _components(conversion, texts["share_button"]),
            }
        except UnsupportedUrlError:
            message = {"content": texts["unsupported"]}
            status = "unsupported"
        except SourceNotFoundError:
            message = {"content": texts["not_found"]}
            status = "not_found"
        except Exception:
            log.exception("discord conversion failed")
            message = {"content": texts["failed"]}
            status = "error"
    if metrics:
        metrics.observe_discord(cmd_kind, status)
    url = f"{_API}/webhooks/{payload['application_id']}/{payload['token']}/messages/@original"
    try:
        resp = await request.app.state.http.patch(url, json=message)
        resp.raise_for_status()
    except Exception:
        log.exception("discord follow-up failed")


@router.post("/interactions", include_in_schema=False)
async def interactions(request: Request, background: BackgroundTasks) -> dict[str, int]:
    public_key = request.app.state.settings.discord_public_key
    if not public_key:
        raise AppError(code="not_found", status=404, message="discord commands are not enabled")
    body = await request.body()
    if not _verify(
        public_key,
        request.headers.get("X-Signature-Ed25519", ""),
        request.headers.get("X-Signature-Timestamp", ""),
        body,
    ):
        raise AppError(code="invalid_signature", status=401, message="invalid request signature")

    payload = json.loads(body)
    if payload.get("type") == _PING:
        return {"type": _PONG}
    if payload.get("type") == _APPLICATION_COMMAND:
        # Discord wants an answer within three seconds, a fresh conversion can
        # take longer: acknowledge now, edit the answer in when it is ready.
        background.add_task(_answer, request, payload)
        return {"type": _DEFERRED_MESSAGE}
    raise AppError(code="unsupported_interaction", status=400, message="unsupported interaction")
