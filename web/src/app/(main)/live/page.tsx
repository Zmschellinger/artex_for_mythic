"use client";

import * as React from "react";

import { useTranslations } from "next-intl";

import { api, sseUrl } from "@/lib/api";
import { MOCK } from "@/lib/mock/enabled";
import type { Activity, AttackMapSnapshot } from "@/lib/types";

import { ActivityFeed } from "./_components/activity-feed";
import { AnalyticsStrip } from "./_components/analytics-strip";
import { AttackGraph } from "./_components/attack-graph";
import { snapshotAtTime, TimelineScrubber } from "./_components/timeline-scrubber";

const POLL_MS = 10_000;
const MAX_EVENTS = 200;
// How long a target node stays "hot" after the last tool_use on it.
const PULSE_MS = 4_000;

export default function LivePage() {
  const t = useTranslations("live");
  const [snapshot, setSnapshot] = React.useState<AttackMapSnapshot | null>(null);
  const [loading, setLoading] = React.useState(true);
  const [events, setEvents] = React.useState<Activity[]>([]);
  // asset_id -> pulse expiry (epoch ms); drives the graph's live-attack highlighting.
  const [pulses, setPulses] = React.useState<Map<number, number>>(new Map());
  // intent_id -> asset_ids from the latest snapshot; maps SSE tool_use events onto target nodes.
  const intentAssetsRef = React.useRef<Map<number, number[]>>(new Map());
  // Timeline scrubber: null = live, epoch ms = replay the map as of that time.
  const [scrubTime, setScrubTime] = React.useState<number | null>(null);

  const refresh = React.useCallback(() => {
    setLoading(true);
    api
      .attackMap()
      .then(setSnapshot)
      .catch(() => {
        /* Keep the last snapshot; the next poll retries */
      })
      .finally(() => setLoading(false));
  }, []);

  // Initial snapshot + 10s polling (heals anything the SSE stream misses).
  React.useEffect(() => {
    refresh();
    const id = setInterval(refresh, POLL_MS);
    return () => clearInterval(id);
  }, [refresh]);

  // Keep the intent -> anchored-assets index fresh for pulse mapping.
  React.useEffect(() => {
    const m = new Map<number, number[]>();
    for (const a of snapshot?.agents ?? []) {
      m.set(
        a.intent_id,
        (a.assets ?? []).map((asset) => asset.asset_id),
      );
    }
    intentAssetsRef.current = m;
  }, [snapshot]);

  // tool_use bump: light up the target nodes the emitting intent is anchored to.
  const bumpPulse = React.useCallback((intentId?: string) => {
    if (!intentId) return;
    const assetIds = intentAssetsRef.current.get(Number(intentId));
    if (!assetIds?.length) return;
    const expiry = Date.now() + PULSE_MS;
    setPulses((prev) => {
      let changed = false;
      const next = new Map(prev);
      for (const id of assetIds) {
        if ((next.get(id) ?? 0) < expiry) {
          next.set(id, expiry);
          changed = true;
        }
      }
      return changed ? next : prev;
    });
  }, []);

  // Global SSE stream: every activity from every running task (cross-task tail).
  React.useEffect(() => {
    if (MOCK) return; // demo builds have no SSE backend; the feed just stays empty
    const es = new EventSource(sseUrl("/api/live/stream"));
    es.onmessage = (e) => {
      let a: Activity;
      try {
        a = JSON.parse(e.data) as Activity;
      } catch {
        return; // ignore malformed frame
      }
      setEvents((prev) => [...prev, a].slice(-MAX_EVENTS));
      if (a.kind === "tool_use") bumpPulse(a.intent_id);
    };
    return () => es.close();
  }, [bumpPulse]);

  // Prune expired pulses so nodes drop back to their resting style.
  React.useEffect(() => {
    const id = setInterval(() => {
      setPulses((prev) => {
        const now = Date.now();
        let changed = false;
        const next = new Map<number, number>();
        for (const [assetId, expiry] of prev) {
          if (expiry > now) next.set(assetId, expiry);
          else changed = true;
        }
        return changed ? next : prev;
      });
    }, 500);
    return () => clearInterval(id);
  }, []);

  const pulseIds = React.useMemo(() => [...pulses.keys()], [pulses]);

  // While scrubbing, the graph sees the approximate historical snapshot; the
  // analytics strip above stays on live stats.
  const visibleSnapshot = React.useMemo(
    () => (snapshot && scrubTime != null ? snapshotAtTime(snapshot, scrubTime) : snapshot),
    [snapshot, scrubTime],
  );

  return (
    <div className="flex flex-1 flex-col gap-4 pb-6">
      {/* Header */}
      <div>
        <h1 className="text-lg font-semibold tracking-tight">{t("title")}</h1>
        <p className="text-xs text-muted-foreground">{t("subtitle")}</p>
      </div>

      {/* Analytics strip */}
      <AnalyticsStrip stats={snapshot?.stats} />

      {/* Timeline scrubber (replay the attack state over time) */}
      <TimelineScrubber snapshot={snapshot} scrubTime={scrubTime} onChange={setScrubTime} />

      {/* Graph + activity feed */}
      <div className="flex min-h-0 flex-1 flex-col gap-4 lg:flex-row">
        <div className="min-h-[480px] flex-1">
          <AttackGraph snapshot={visibleSnapshot} pulseIds={pulseIds} onRefresh={refresh} loading={loading} />
        </div>
        <div className="min-h-[320px] w-full shrink-0 lg:w-96">
          <ActivityFeed events={events} />
        </div>
      </div>
    </div>
  );
}
