"use client";

import { useTranslations } from "next-intl";

import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import type { LiveStats } from "@/lib/types";

// AnalyticsStrip renders the row of aggregate stat cards at the top of the Live
// screen. Values come from the attack-map snapshot poll; "—" while the first
// snapshot has not landed yet.
export function AnalyticsStrip({ stats }: { stats?: LiveStats }) {
  const t = useTranslations("live.stats");
  const v = (n: number | undefined) => (n === undefined ? "—" : n.toLocaleString("en-US"));

  const cards: { key: string; label: string; value: string; sub?: string }[] = [
    { key: "tasks", label: t("activeTasks"), value: v(stats?.active_tasks) },
    { key: "intents", label: t("runningIntents"), value: v(stats?.running_intents) },
    { key: "findings", label: t("findings"), value: v(stats?.total_findings) },
    { key: "tools", label: t("toolCalls"), value: v(stats?.tool_calls_last_5min) },
    {
      key: "assets",
      label: t("assetsTested"),
      value: stats ? `${v(stats.assets_tested)} / ${v(stats.assets_in_scope)}` : "— / —",
      sub: t("assetsInScope", { count: stats?.assets_in_scope ?? 0 }),
    },
  ];

  return (
    <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5">
      {cards.map((c) => (
        <Card key={c.key} className="gap-1">
          <CardHeader className="pb-0">
            <CardTitle className="text-[10px] font-medium text-muted-foreground">{c.label}</CardTitle>
            <div className="text-2xl font-semibold tabular-nums">{c.value}</div>
          </CardHeader>
          <CardContent className="text-[10px] text-muted-foreground">{c.sub ?? " "}</CardContent>
        </Card>
      ))}
    </div>
  );
}
