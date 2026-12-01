from __future__ import annotations

from collections import defaultdict
from dataclasses import dataclass, field

_LATENCY_BUCKETS: tuple[float, ...] = (0.05, 0.1, 0.25, 0.5, 1.0, 2.5, 5.0, 10.0)


def _escape_label(value: str) -> str:
    return value.replace("\\", "\\\\").replace("\n", "\\n").replace('"', '\\"')


def _fmt_labels(labels: dict[str, str]) -> str:
    inner = ",".join(f'{k}="{_escape_label(v)}"' for k, v in labels.items())
    return f"{{{inner}}}"


@dataclass
class _HistogramState:
    counts: list[int] = field(default_factory=lambda: [0] * (len(_LATENCY_BUCKETS) + 1))
    total: float = 0.0
    count: int = 0

    def observe(self, duration_seconds: float) -> None:
        self.total += duration_seconds
        self.count += 1
        for idx, upper in enumerate(_LATENCY_BUCKETS):
            if duration_seconds <= upper:
                self.counts[idx] += 1
        self.counts[-1] += 1


class MetricsRegistry:
    """In-memory Prometheus text-format registry for linkhop backend telemetry."""

    def __init__(self) -> None:
        self._adapter_requests: dict[tuple[str, str, str], int] = defaultdict(int)
        self._adapter_latency: dict[tuple[str, str], _HistogramState] = defaultdict(_HistogramState)
        self._matches: dict[tuple[str, str], int] = defaultdict(int)
        self._cache: dict[str, int] = defaultdict(int)
        self._discord: dict[tuple[str, str], int] = defaultdict(int)

    def observe_adapter(
        self, adapter: str, operation: str, duration_seconds: float, *, ok: bool
    ) -> None:
        status = "ok" if ok else "error"
        self._adapter_requests[(adapter, operation, status)] += 1
        self._adapter_latency[(adapter, operation)].observe(max(0.0, duration_seconds))

    def observe_match(self, service: str, outcome: str) -> None:
        self._matches[(service, outcome)] += 1

    def observe_cache(self, hit: bool) -> None:
        self._cache["hit" if hit else "miss"] += 1

    def observe_discord(self, command: str, status: str) -> None:
        self._discord[(command, status)] += 1

    def render(self) -> str:
        lines: list[str] = []

        lines.append("# HELP linkhop_adapter_requests_total Adapter calls by outcome.")
        lines.append("# TYPE linkhop_adapter_requests_total counter")
        for (adapter, operation, status), val in sorted(self._adapter_requests.items()):
            lbl = _fmt_labels({"adapter": adapter, "operation": operation, "status": status})
            lines.append(f"linkhop_adapter_requests_total{lbl} {val}")

        lines.append(
            "# HELP linkhop_adapter_duration_seconds Adapter request latency in seconds."
        )
        lines.append("# TYPE linkhop_adapter_duration_seconds histogram")
        for (adapter, operation), hist in sorted(self._adapter_latency.items()):
            for idx, upper in enumerate(_LATENCY_BUCKETS):
                lbl = _fmt_labels({"adapter": adapter, "operation": operation, "le": str(upper)})
                lines.append(f"linkhop_adapter_duration_seconds_bucket{lbl} {hist.counts[idx]}")
            inf_lbl = _fmt_labels({"adapter": adapter, "operation": operation, "le": "+Inf"})
            lines.append(f"linkhop_adapter_duration_seconds_bucket{inf_lbl} {hist.counts[-1]}")
            base_lbl = _fmt_labels({"adapter": adapter, "operation": operation})
            lines.append(f"linkhop_adapter_duration_seconds_sum{base_lbl} {hist.total:.6f}")
            lines.append(f"linkhop_adapter_duration_seconds_count{base_lbl} {hist.count}")

        lines.append(
            "# HELP linkhop_matches_total Target conversion outcomes by service and match type."
        )
        lines.append("# TYPE linkhop_matches_total counter")
        for (service, outcome), val in sorted(self._matches.items()):
            lbl = _fmt_labels({"service": service, "outcome": outcome})
            lines.append(f"linkhop_matches_total{lbl} {val}")

        lines.append("# HELP linkhop_cache_total Conversion cache lookups by result.")
        lines.append("# TYPE linkhop_cache_total counter")
        for result, val in sorted(self._cache.items()):
            lbl = _fmt_labels({"result": result})
            lines.append(f"linkhop_cache_total{lbl} {val}")

        lines.append("# HELP linkhop_discord_commands_total Discord commands handled by outcome.")
        lines.append("# TYPE linkhop_discord_commands_total counter")
        for (command, status), val in sorted(self._discord.items()):
            lbl = _fmt_labels({"command": command, "status": status})
            lines.append(f"linkhop_discord_commands_total{lbl} {val}")

        return "\n".join(lines) + "\n"
