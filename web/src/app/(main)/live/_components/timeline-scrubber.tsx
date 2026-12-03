"use client";

import * as React from "react";

import { Pause, Play } from "lucide-react";
import { useTranslations } from "next-intl";

import { Button } from "@/components/ui/button";
import { getDateLocale } from "@/i18n/datetime";
import type { AttackMapSnapshot } from "@/lib/types";
import { cn } from "@/lib/utils";

// Playback: one tick every 100ms advances the timeline by 200ms (2x speed),
// looping back to the start once the playhead passes "now".
const TICK_MS = 100;
const PLAY_SPEED = 2;
// Fallback window when no agent carries a parsable started_at.
const FALLBACK_RANGE_MS = 3_600_000;

// Approximate the snapshot as it looked at scrubMs: keep agents whose intent
// had already started, and targets anchored to one of them or already marked
// compromised (finding_count > 0 doubles as a "tested before" proxy — the
// snapshot carries no per-target timestamps). This is a visual replay aid,
// not a forensic timeline.
export function snapshotAtTime(snapshot: AttackMapSnapshot, scrubMs: number): AttackMapSnapshot {
  const agents = (snapshot.agents ?? []).filter((a) => !a.started_at || Date.parse(a.started_at) <= scrubMs);
  const activeAssetIds = new Set<number>();
  for (const a of agents) for (const asset of a.assets ?? []) activeAssetIds.add(asset.asset_id);
  const targets = (snapshot.targets ?? []).filter((t) => activeAssetIds.has(t.asset_id) || t.finding_count > 0);
  return { ...snapshot, agents, targets };
}

function fmtClock(ms: number): string {
  return new Date(ms).toLocaleTimeString(getDateLocale(), { hour12: false });
}

// Horizontal replay control above the graph. scrubTime is null in live mode;
// dragging the slider or pressing play drops the map into a historical view,
// and the "Live" button jumps back to the current state.
export function TimelineScrubber({
  snapshot,
  scrubTime,
  onChange,
}: {
  snapshot: AttackMapSnapshot | null;
  scrubTime: number | null;
  onChange: React.Dispatch<React.SetStateAction<number | null>>;
}) {
  const t = useTranslations("live.graph");
  const [playing, setPlaying] = React.useState(false);

  // Slider window: earliest agent start .. now (refreshed on every snapshot poll).
  const [range, setRange] = React.useState<{ min: number; max: number } | null>(null);
  React.useEffect(() => {
    const now = Date.now();
    let min = Number.POSITIVE_INFINITY;
    for (const a of snapshot?.agents ?? []) {
      if (!a.started_at) continue;
      const ms = Date.parse(a.started_at);
      if (!Number.isNaN(ms) && ms < min) min = ms;
    }
    if (!Number.isFinite(min) || min >= now) min = now - FALLBACK_RANGE_MS;
    setRange({ min, max: now });
  }, [snapshot]);

  // Auto-advance while playing (functional update keeps the tick race-free).
  React.useEffect(() => {
    if (!playing || !range) return;
    const id = setInterval(() => {
      onChange((prev) => {
        const cur = prev ?? range.min;
        const next = cur + TICK_MS * PLAY_SPEED;
        return next >= range.max ? range.min : next;
      });
    }, TICK_MS);
    return () => clearInterval(id);
  }, [playing, range, onChange]);

  const togglePlay = () => {
    if (!playing && range && scrubTime == null) {
      // Starting playback from live: rewind to the beginning of the window.
      onChange(range.min);
    }
    setPlaying((p) => !p);
  };

  const goLive = () => {
    setPlaying(false);
    onChange(null);
  };

  const value = scrubTime ?? range?.max ?? 0;
  const live = scrubTime == null;

  return (
    <div className="text-muted-foreground flex items-center gap-2.5 text-xs">
      <span className="shrink-0 font-medium">{t("timelineTitle")}</span>
      <Button
        variant="outline"
        size="icon-xs"
        disabled={!range}
        onClick={togglePlay}
        title={playing ? t("timelinePause") : t("timelinePlay")}
        aria-label={playing ? t("timelinePause") : t("timelinePlay")}
      >
        {playing ? <Pause /> : <Play />}
      </Button>
      <input
        type="range"
        className="accent-primary h-1.5 min-w-0 flex-1 cursor-pointer disabled:cursor-not-allowed disabled:opacity-50"
        min={range?.min ?? 0}
        max={range?.max ?? 0}
        step={1000}
        value={value}
        disabled={!range}
        onChange={(e) => {
          setPlaying(false);
          onChange(Number(e.currentTarget.value));
        }}
        aria-label={t("timelineTitle")}
      />
      <span
        className={cn(
          "w-16 shrink-0 text-right font-mono tabular-nums",
          live && "text-green-600 font-semibold dark:text-green-400",
        )}
      >
        {live ? t("timelineLive") : fmtClock(value)}
      </span>
      <Button variant={live ? "secondary" : "outline"} size="xs" onClick={goLive} disabled={live}>
        {t("timelineLive")}
      </Button>
    </div>
  );
}
