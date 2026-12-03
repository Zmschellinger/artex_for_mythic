"use client";

import * as React from "react";

import type { Graph as G6Graph, NodeBadgeStyleProps } from "@antv/g6";
import {
  AppWindow,
  Building2,
  Flame,
  Globe,
  Link2,
  type LucideIcon,
  Radio,
  RefreshCw,
  Search,
  Server,
  Waypoints,
  X,
} from "lucide-react";
import { useTranslations } from "next-intl";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { ScrollArea } from "@/components/ui/scroll-area";
import { Sheet, SheetContent, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { getDateLocale } from "@/i18n/datetime";
import { api } from "@/lib/api";
import { hostColor } from "@/lib/host-color";
import type { AttackMapSnapshot, CommandRecord, LiveAgent, LiveTarget, LiveTask } from "@/lib/types";
import { cn } from "@/lib/utils";

// Node sizing: base 30, +5 per active agent, +2 per recent tool, capped at 60.
const BASE_SIZE = 30;
const SIZE_CAP = 60;
// Nodes at least this large carry a label; smaller ones stay bare (too cramped).
const LABEL_MIN_SIZE = 36;
// Company hub nodes group targets that share the same company string. Same size
// and fill as the coverage graph's company nodes for a shared visual language.
const COMPANY_SIZE = 46;
const COMPANY_FILL = "#64748b";
// Past this many same-type targets under one company the rest fold away behind a
// "show more" node; each expansion reveals FOLD_STEP more (coverage-graph pattern).
const FOLD_LIMIT = 15;
const FOLD_STEP = 20;
// A live tool_use "pulse" thickens the stroke further for a few seconds.
const PULSE_STROKE = "#fbbf24";
// Target-search hit: yellow 2px ring at full opacity (misses dim out).
const SEARCH_STROKE = "#facc15";
const SEARCH_HIT_WIDTH = 2;
const SEARCH_DIM_OPACITY = 0.15;
// Heatmap mode: severity gradient over finding_count (halo/✕ stay as-is —
// they encode attack state, not severity).
const HEATMAP_0 = "#94a3b8"; // no findings
const HEATMAP_LOW = "#fecaca"; // 1-2
const HEATMAP_MID = "#f87171"; // 3-5
const HEATMAP_HIGH = "#dc2626"; // 6+
// Search keystrokes settle before restyling the graph.
const SEARCH_DEBOUNCE_MS = 200;
// Attack-result cross overlay: black = attacked with no findings, red = compromised.
const CROSS_BLACK = "#0f172a";
const CROSS_RED = "#dc2626";
const CROSS_CHAR = "✕";
// How many of the target's latest tool calls the detail sheet lists.
const COMMANDS_SHOWN = 5;

// ---------------------------------------------------------------------------
// Asset-kind visual language (icons + hex colors), mirrored from
// coverage-graph-tab.tsx so both graphs read as one system. Keep in sync.
// ---------------------------------------------------------------------------
type KindMeta = { icon: LucideIcon; iconBg: string; hex: string };

const kindMeta: Record<string, KindMeta> = {
  company: { icon: Building2, iconBg: "bg-slate-500", hex: "#64748b" },
  root_domain: { icon: Globe, iconBg: "bg-indigo-500", hex: "#6366f1" },
  subdomain: { icon: Waypoints, iconBg: "bg-blue-500", hex: "#3b82f6" },
  ip: { icon: Server, iconBg: "bg-cyan-600", hex: "#0891b2" },
  service: { icon: Radio, iconBg: "bg-amber-500", hex: "#f59e0b" },
  app: { icon: AppWindow, iconBg: "bg-fuchsia-500", hex: "#d946ef" },
  endpoint: { icon: Link2, iconBg: "bg-rose-500", hex: "#f43f5e" },
};
// Unknown asset types (live data is open-ended) fall back to a neutral marker.
const FALLBACK_META: KindMeta = { icon: Waypoints, iconBg: "bg-neutral-500", hex: "#64748b" };

function metaFor(type: string): KindMeta {
  return kindMeta[type] ?? FALLBACK_META;
}

// G6 node icons use the platform's lucide icons for consistency: lucide SVG paths
// (v1.22) are rendered into white-stroked data URIs and used as node iconSrc
// (white reads clearly on both solid and faded backgrounds). Hand-inlined to
// avoid react-dom/server issues in the React19/Next client bundle — same
// technique and path data as coverage-graph-tab.tsx.
function svgUri(inner: string, filled = false): string {
  const attrs = filled
    ? 'fill="#fff" stroke="none"'
    : 'fill="none" stroke="#fff" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"';
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" ${attrs}>${inner}</svg>`;
  return `data:image/svg+xml,${encodeURIComponent(svg)}`;
}

const KIND_ICON: Record<string, string> = {
  company: svgUri(
    '<path d="M10 12h4"/><path d="M10 8h4"/><path d="M14 21v-3a2 2 0 0 0-4 0v3"/><path d="M6 10H4a2 2 0 0 0-2 2v7a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2V9a2 2 0 0 0-2-2h-2"/><path d="M6 21V5a2 2 0 0 1 2-2h8a2 2 0 0 1 2 2v16"/>',
  ),
  root_domain: svgUri(
    '<circle cx="12" cy="12" r="10"/><path d="M12 2a14.5 14.5 0 0 0 0 20 14.5 14.5 0 0 0 0-20"/><path d="M2 12h20"/>',
  ),
  subdomain: svgUri(
    '<path d="m10.586 5.414-5.172 5.172"/><path d="m18.586 13.414-5.172 5.172"/><path d="M6 12h12"/><circle cx="12" cy="20" r="2"/><circle cx="12" cy="4" r="2"/><circle cx="20" cy="12" r="2"/><circle cx="4" cy="12" r="2"/>',
  ),
  ip: svgUri(
    '<rect width="20" height="8" x="2" y="2" rx="2" ry="2"/><rect width="20" height="8" x="2" y="14" rx="2" ry="2"/><line x1="6" x2="6.01" y1="6" y2="6"/><line x1="6" x2="6.01" y1="18" y2="18"/>',
  ),
  service: svgUri(
    '<path d="M16.247 7.761a6 6 0 0 1 0 8.478"/><path d="M19.075 4.933a10 10 0 0 1 0 14.134"/><path d="M4.925 19.067a10 10 0 0 1 0-14.134"/><path d="M7.753 16.239a6 6 0 0 1 0-8.478"/><circle cx="12" cy="12" r="2"/>',
  ),
  app: svgUri(
    '<rect x="2" y="4" width="20" height="16" rx="2"/><path d="M10 4v4"/><path d="M2 8h20"/><path d="M6 4v4"/>',
  ),
  endpoint: svgUri(
    '<path d="M9 17H7A5 5 0 0 1 7 7h2"/><path d="M15 7h2a5 5 0 1 1 0 10h-2"/><line x1="8" x2="16" y1="12" y2="12"/>',
  ),
};
const FALLBACK_ICON = KIND_ICON.subdomain;

const FOLD_ICON = svgUri(
  '<circle cx="5" cy="12" r="1.6"/><circle cx="12" cy="12" r="1.6"/><circle cx="19" cy="12" r="1.6"/>',
  true,
);

// ---------------------------------------------------------------------------
// Attack state
// ---------------------------------------------------------------------------
type CrossMark = "none" | "black" | "red";

// Attack-result overlay precedence: compromised > attacked-clean > untested.
function crossOf(t: LiveTarget): CrossMark {
  if (t.finding_count > 0) return "red";
  if (t.tested) return "black";
  return "none";
}

// Detail-sheet status label key for a target's attack-result state (the live
// "under attack" state is a separate, additive chip).
function statusKeyOf(t: LiveTarget): "statusCompromised" | "statusAttacked" | "statusUntested" {
  if (t.finding_count > 0) return "statusCompromised";
  if (t.tested) return "statusAttacked";
  return "statusUntested";
}

function targetNodeId(assetId: number): string {
  return `t:${assetId}`;
}

// Severity heatmap fill for a target's finding count (red gradient; 0 = gray).
function severityFill(count: number): string {
  if (count >= 6) return HEATMAP_HIGH;
  if (count >= 3) return HEATMAP_MID;
  if (count >= 1) return HEATMAP_LOW;
  return HEATMAP_0;
}

function targetSize(t: LiveTarget): number {
  return Math.min(SIZE_CAP, BASE_SIZE + t.active_agents.length * 5 + t.recent_tools.length * 2);
}

function trunc(s: string, n = 24): string {
  return s.length > n ? `${s.slice(0, n - 1)}…` : s;
}

// ---------------------------------------------------------------------------
// Folding: full target list -> visible node/edge set (per company + kind).
// ---------------------------------------------------------------------------
type FoldNode = {
  hub: false;
  fold: true;
  key: string;
  groupId: string;
  parentKey: string;
  kind: string;
  hidden: LiveTarget[];
};
type HubNode = { hub: true; fold: false; key: string; company: string };
type TargetRenderNode = { hub: false; fold: false; key: string; node: LiveTarget };
type RenderNode = HubNode | TargetRenderNode | FoldNode;

// Busiest first (under attack, then compromised, then alphabetical) so the fold
// hides the least interesting tail — same idea as the coverage graph's
// tested-first ordering.
function targetRank(t: LiveTarget): number {
  return (t.active_agents.length > 0 ? 2 : 0) + (t.finding_count > 0 ? 1 : 0);
}
function sortTargets(a: LiveTarget, b: LiveTarget): number {
  const ra = targetRank(a);
  const rb = targetRank(b);
  if (ra !== rb) return rb - ra;
  return (a.label || "").localeCompare(b.label || "");
}

function computeVisible(
  targets: LiveTarget[],
  expanded: Map<string, number>,
): { renderNodes: RenderNode[]; edges: { source: string; target: string }[] } {
  const renderNodes: RenderNode[] = [];
  const edges: { source: string; target: string }[] = [];

  const byCompany = new Map<string, LiveTarget[]>();
  for (const t of targets) {
    if (!t.company) {
      // No company grouping: the target floats on its own.
      renderNodes.push({ hub: false, fold: false, key: targetNodeId(t.asset_id), node: t });
      continue;
    }
    const arr = byCompany.get(t.company);
    if (arr) arr.push(t);
    else byCompany.set(t.company, [t]);
  }

  for (const [company, arr] of byCompany) {
    const hubKey = `c:${company}`;
    renderNodes.push({ hub: true, fold: false, key: hubKey, company });
    const groups = new Map<string, LiveTarget[]>();
    for (const t of arr) {
      const g = groups.get(t.type);
      if (g) g.push(t);
      else groups.set(t.type, [t]);
    }
    for (const [kind, list] of groups) {
      list.sort(sortTargets);
      const groupId = `${hubKey}::${kind}`;
      const shown = expanded.get(groupId) ?? FOLD_LIMIT;
      for (const t of list.slice(0, shown)) {
        const id = targetNodeId(t.asset_id);
        renderNodes.push({ hub: false, fold: false, key: id, node: t });
        edges.push({ source: id, target: hubKey });
      }
      const hidden = list.slice(shown);
      if (hidden.length > 0) {
        const foldKey = `fold:${groupId}`;
        renderNodes.push({ hub: false, fold: true, key: foldKey, groupId, parentKey: hubKey, kind, hidden });
        edges.push({ source: foldKey, target: hubKey });
      }
    }
  }
  return { renderNodes, edges };
}

// ---------------------------------------------------------------------------
// G6 data mapping. Custom fields sit at the node top level (G6 v5 convention —
// style and layout callbacks read d.<field> directly, same as coverage-graph-tab).
// ---------------------------------------------------------------------------
type G6NodeDatum = {
  id: string;
  hub: boolean;
  fold: boolean;
  icon: string;
  fill: string;
  hostFill: string; // host-derived color; paints the halo ring in both modes
  size: number;
  lbl: string;
  active: boolean; // under attack -> host-colored halo ring
  pulsing: boolean; // transient tool_use flash -> amber stroke
  tested: boolean;
  cross: CrossMark;
  searchHit: boolean; // matches the active target search -> yellow ring, full opacity
  searchDim: boolean; // misses the active search -> faded out
};

function toG6Nodes(
  renderNodes: RenderNode[],
  pulses: ReadonlySet<number>,
  moreLabel: (count: number, kind: string) => string,
  opts: { heatmap: boolean; matches: ReadonlySet<number> | null },
): G6NodeDatum[] {
  return renderNodes.map((rn) => {
    if (rn.hub) {
      return {
        id: rn.key,
        hub: true,
        fold: false,
        icon: KIND_ICON.company,
        fill: COMPANY_FILL,
        hostFill: COMPANY_FILL,
        size: COMPANY_SIZE,
        lbl: trunc(rn.company),
        active: false,
        pulsing: false,
        tested: true,
        cross: "none",
        searchHit: false,
        searchDim: false,
      };
    }
    if (rn.fold) {
      return {
        id: rn.key,
        hub: false,
        fold: true,
        icon: FOLD_ICON,
        fill: "#f1f5f9",
        hostFill: "#f1f5f9",
        size: 24,
        lbl: moreLabel(rn.hidden.length, rn.kind),
        active: false,
        pulsing: false,
        tested: false,
        cross: "none",
        searchHit: false,
        searchDim: false,
      };
    }
    const t = rn.node;
    const size = targetSize(t);
    const hostFill = hostColor(t.host || t.label);
    const hit = opts.matches?.has(t.asset_id) ?? false;
    return {
      id: rn.key,
      hub: false,
      fold: false,
      icon: KIND_ICON[t.type] ?? FALLBACK_ICON,
      fill: opts.heatmap ? severityFill(t.finding_count) : hostFill,
      hostFill,
      size,
      // Labels only on nodes large enough for them.
      lbl: size >= LABEL_MIN_SIZE ? trunc(t.label) : "",
      active: t.active_agents.length > 0,
      pulsing: pulses.has(t.asset_id),
      tested: t.tested,
      cross: crossOf(t),
      searchHit: hit,
      searchDim: opts.matches != null && !hit,
    };
  });
}

type GraphDataShape = { nodes: G6NodeDatum[]; edges: { source: string; target: string }[] };

const nd = (d: unknown) => d as G6NodeDatum;

function nodeStroke(d: G6NodeDatum): string {
  if (d.searchHit) return SEARCH_STROKE;
  if (d.hub) return "#475569";
  if (d.pulsing) return PULSE_STROKE;
  return "#94a3b8";
}
function nodeLineWidth(d: G6NodeDatum): number {
  if (d.searchHit) return SEARCH_HIT_WIDTH;
  if (d.pulsing) return 4;
  return 1;
}
// Fill opacity: search dims misses harder than "untested"; hits always full.
function nodeFillOpacity(d: G6NodeDatum): number {
  if (d.searchHit) return 1;
  if (d.searchDim) return SEARCH_DIM_OPACITY;
  return d.hub || d.fold || d.tested ? 1 : 0.45;
}
// Repulsion per node class: hubs push hard, fold markers barely, targets medium.
function chargeStrength(d: G6NodeDatum): number {
  if (d.hub) return -300;
  if (d.fold) return -60;
  return -140;
}

// Attack-result overlay: a small circular ✕ chip pinned to the node's top-right
// corner — black for attacked-with-no-findings, red for compromised.
function crossBadges(d: G6NodeDatum): NodeBadgeStyleProps[] {
  if (d.hub || d.fold || d.cross === "none") return [];
  return [
    {
      text: CROSS_CHAR,
      placement: "right-top",
      backgroundFill: d.cross === "red" ? CROSS_RED : CROSS_BLACK,
      fill: "#ffffff",
      fontSize: 9,
      fontWeight: 800,
      padding: [1, 2, 1, 2],
    },
  ];
}

// ---------------------------------------------------------------------------
// Command history helpers (detail sheet)
// ---------------------------------------------------------------------------
// The attack map is global across tasks while the commands API filters by task
// only, so resolve the task anchoring this target via a running agent, falling
// back to the first running task.
function taskForTarget(target: LiveTarget, agents: LiveAgent[], tasks: LiveTask[]): number | undefined {
  const agent = agents.find((a) => (a.assets ?? []).some((asset) => asset.asset_id === target.asset_id));
  if (agent) return agent.task_id;
  return tasks[0]?.id;
}

// Client-side target filter: a tool call counts as "against this target" when
// its raw input mentions the target's host or label.
function mentionsTarget(c: CommandRecord, target: LiveTarget): boolean {
  const needle = (target.host || target.label || "").toLowerCase();
  if (needle.length < 4) return false;
  return c.command.toLowerCase().includes(needle);
}

function fmtTime(ts: string): string {
  return new Date(ts).toLocaleString(getDateLocale(), {
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
  });
}

// toolInput unwraps {"command":"…"} to the bare string; other tools show their JSON args.
function toolInput(raw: string): string {
  try {
    const obj = JSON.parse(raw) as { command?: unknown };
    if (obj && typeof obj.command === "string") return obj.command;
    return JSON.stringify(obj);
  } catch {
    /* not JSON */
  }
  return raw;
}

function truncateCmd(s: string, maxLen = 110): string {
  const first = s.split("\n")[0];
  return first.length <= maxLen ? first : `${first.slice(0, maxLen)}…`;
}

// ---------------------------------------------------------------------------
// Detail sheets (node click)
// ---------------------------------------------------------------------------
function DetailRow({ label, children }: { label: string; children: React.ReactNode }) {
  if (children === undefined || children === null || children === "") return null;
  return (
    <div className="flex items-start gap-3 py-1 text-sm">
      <span className="w-24 shrink-0 text-muted-foreground">{label}</span>
      <span className="text-foreground min-w-0 flex-1 break-words">{children}</span>
    </div>
  );
}

function TargetSheet({
  target,
  agents,
  tasks,
  onOpenChange,
}: {
  target: LiveTarget | null;
  agents: LiveAgent[];
  tasks: LiveTask[];
  onOpenChange: (open: boolean) => void;
}) {
  const t = useTranslations("live.target");
  const tg = useTranslations("live.graph");
  const meta = target ? metaFor(target.type) : null;
  const Icon = meta?.icon;
  let kindText = "";
  if (target) {
    const key = `kind.${target.type}`;
    kindText = tg.has(key) ? tg(key) : target.type;
  }
  const underAttack = (target?.active_agents.length ?? 0) > 0;
  const statusKey = target == null ? null : statusKeyOf(target);

  // Last commands against this target: fetched from the anchoring task's tool
  // history, preferring calls whose input mentions the target itself.
  const [commands, setCommands] = React.useState<CommandRecord[] | null>(null);
  const [commandScope, setCommandScope] = React.useState<"target" | "task" | null>(null);
  React.useEffect(() => {
    setCommands(null);
    setCommandScope(null);
    if (!target) return;
    const taskId = taskForTarget(target, agents, tasks);
    if (taskId == null) {
      setCommands([]);
      return;
    }
    let cancelled = false;
    api
      .commands({ task: String(taskId), size: 50 })
      .then((r) => {
        if (cancelled) return;
        const all = [...(r.commands ?? [])].sort((a, b) => b.created_at.localeCompare(a.created_at));
        const mine = all.filter((c) => mentionsTarget(c, target));
        if (mine.length > 0) {
          setCommands(mine.slice(0, COMMANDS_SHOWN));
          setCommandScope("target");
        } else {
          setCommands(all.slice(0, COMMANDS_SHOWN));
          setCommandScope("task");
        }
      })
      .catch(() => {
        if (!cancelled) setCommands([]);
      });
    return () => {
      cancelled = true;
    };
  }, [target, agents, tasks]);

  return (
    <Sheet open={target !== null} onOpenChange={onOpenChange}>
      <SheetContent side="right" className="flex w-full flex-col gap-0 p-0 data-[side=right]:sm:max-w-md">
        {target && meta && Icon && (
          <>
            <SheetHeader className="border-b p-4">
              <div className="flex items-center gap-2.5 pr-8">
                <span
                  className={cn("flex size-9 shrink-0 items-center justify-center rounded-lg shadow-sm", meta.iconBg)}
                >
                  <Icon className="size-4.5 text-white" />
                </span>
                <div className="min-w-0">
                  <SheetTitle className="text-base leading-tight" title={target.label}>
                    {trunc(target.label, 42)}
                  </SheetTitle>
                  <span className="text-muted-foreground truncate font-mono text-xs">
                    {target.host || target.label}
                  </span>
                </div>
              </div>
            </SheetHeader>
            <ScrollArea className="min-h-0 flex-1">
              <div className="flex w-full min-w-0 flex-col gap-4 p-4">
                {/* Status: live + result state chips */}
                <section className="flex flex-wrap items-center gap-1.5">
                  {underAttack && (
                    <span className="inline-flex items-center gap-1.5 rounded-md bg-amber-500 px-2 py-0.5 text-xs font-semibold text-white">
                      <span className="size-1.5 animate-pulse rounded-full bg-white" />
                      {t("statusUnderAttack")}
                    </span>
                  )}
                  {statusKey === "statusCompromised" && (
                    <span className="inline-flex items-center rounded-md bg-red-600 px-2 py-0.5 text-xs font-bold tracking-wide text-white">
                      {t("statusCompromised")}
                    </span>
                  )}
                  {statusKey === "statusAttacked" && (
                    <span className="inline-flex items-center rounded-md bg-slate-900 px-2 py-0.5 text-xs font-medium text-white dark:bg-slate-700">
                      {t("statusAttacked")}
                    </span>
                  )}
                  {statusKey === "statusUntested" && (
                    <span className="text-muted-foreground inline-flex items-center rounded-md border px-2 py-0.5 text-xs">
                      {t("statusUntested")}
                    </span>
                  )}
                </section>

                <section>
                  <h4 className="text-muted-foreground mb-1 text-xs font-medium">{t("attributes")}</h4>
                  <DetailRow label={t("type")}>{kindText}</DetailRow>
                  <DetailRow label={t("company")}>{target.company}</DetailRow>
                  <DetailRow label={t("host")}>
                    <span className="font-mono text-xs break-all">{target.host || target.label}</span>
                  </DetailRow>
                  <DetailRow label={t("assetId")}>
                    <span className="font-mono text-xs">#{target.asset_id}</span>
                  </DetailRow>
                  <DetailRow label={t("findings")}>
                    <span
                      className={cn(
                        "font-semibold tabular-nums",
                        target.finding_count > 0 && "text-red-600 dark:text-red-400",
                      )}
                    >
                      {target.finding_count}
                    </span>
                  </DetailRow>
                </section>

                <section>
                  <h4 className="text-muted-foreground mb-1.5 text-xs font-medium">{t("agents")}</h4>
                  {target.active_agents.length > 0 ? (
                    <div className="flex flex-col gap-1.5">
                      {target.active_agents.map((w) => {
                        const agent = agents.find((a) => a.worker === w);
                        return (
                          <div key={w} className="bg-muted/50 rounded-md px-2 py-1.5 text-xs">
                            <div className="flex flex-wrap items-center gap-2">
                              <Badge variant="secondary" className="font-mono text-[10px]">
                                {w}
                              </Badge>
                              {agent && (
                                <span className="text-muted-foreground">{t("taskRef", { id: agent.task_id })}</span>
                              )}
                            </div>
                            {agent?.intent_summary && (
                              <p className="text-foreground mt-1 leading-snug">{agent.intent_summary}</p>
                            )}
                          </div>
                        );
                      })}
                    </div>
                  ) : (
                    <p className="text-xs text-muted-foreground">{tg("noAgents")}</p>
                  )}
                </section>

                <section>
                  <h4 className="text-muted-foreground mb-1.5 text-xs font-medium">{t("tools")}</h4>
                  {target.recent_tools.length > 0 ? (
                    <div className="flex flex-wrap gap-1.5">
                      {target.recent_tools.map((tool) => (
                        <Badge key={tool} variant="outline" className="font-mono text-[10px]">
                          {tool}
                        </Badge>
                      ))}
                    </div>
                  ) : (
                    <p className="text-xs text-muted-foreground">{tg("noTools")}</p>
                  )}
                </section>

                <section>
                  <h4 className="text-muted-foreground mb-1.5 text-xs font-medium">{t("lastCommands")}</h4>
                  {commandScope && (
                    <p className="text-muted-foreground mb-1.5 text-[11px] leading-snug">
                      {commandScope === "target" ? t("commandsForTarget") : t("commandsForTask")}
                    </p>
                  )}
                  {commands == null && <p className="text-xs text-muted-foreground">…</p>}
                  {commands != null && commands.length === 0 && (
                    <p className="text-xs text-muted-foreground">{t("noCommands")}</p>
                  )}
                  {commands != null && commands.length > 0 && (
                    <div className="flex flex-col gap-1.5">
                      {commands.map((c) => (
                        <div key={c.id} className="bg-muted/50 rounded-md border px-2 py-1.5 text-xs">
                          <div className="flex flex-wrap items-center gap-2">
                            <Badge variant="outline" className="font-mono text-[10px]">
                              {c.tool}
                            </Badge>
                            <span className="text-muted-foreground font-mono">{c.worker}</span>
                            {c.is_error && (
                              <span className="font-semibold text-red-600 dark:text-red-400">{t("cmdError")}</span>
                            )}
                            <span className="text-muted-foreground ml-auto tabular-nums">{fmtTime(c.created_at)}</span>
                          </div>
                          <p className="text-muted-foreground mt-1 font-mono break-all">
                            {truncateCmd(toolInput(c.command))}
                          </p>
                        </div>
                      ))}
                    </div>
                  )}
                </section>
              </div>
            </ScrollArea>
          </>
        )}
      </SheetContent>
    </Sheet>
  );
}

function FoldSheet({
  fold,
  onOpenChange,
  onShowMore,
  onPick,
}: {
  fold: FoldNode | null;
  onOpenChange: (open: boolean) => void;
  onShowMore: (groupId: string) => void;
  onPick: (n: LiveTarget) => void;
}) {
  const t = useTranslations("live.graph");
  const meta = fold ? metaFor(fold.kind) : null;
  const Icon = meta?.icon;
  let kindLabel = "";
  if (fold) {
    const key = `kind.${fold.kind}`;
    kindLabel = t.has(key) ? t(key) : fold.kind;
  }
  return (
    <Sheet open={fold !== null} onOpenChange={onOpenChange}>
      <SheetContent side="right" className="flex w-full flex-col gap-0 p-0 data-[side=right]:sm:max-w-md">
        {fold && meta && Icon && (
          <>
            <SheetHeader className="border-b p-4">
              <SheetTitle className="text-base">
                {t("foldTitle", { kind: kindLabel, count: fold.hidden.length })}
              </SheetTitle>
              <p className="text-muted-foreground text-xs">{t("foldHint")}</p>
            </SheetHeader>
            <ScrollArea className="min-h-0 flex-1">
              <div className="flex flex-col gap-1 p-3">
                {fold.hidden.map((n) => {
                  const cross = crossOf(n);
                  return (
                    <button
                      key={n.asset_id}
                      type="button"
                      onClick={() => onPick(n)}
                      className="hover:bg-accent flex items-center gap-2 rounded-md px-2 py-1.5 text-left text-sm"
                    >
                      <span
                        className={cn(
                          "flex size-5 shrink-0 items-center justify-center rounded",
                          n.tested ? meta.iconBg : "bg-neutral-400 dark:bg-neutral-600",
                        )}
                      >
                        <Icon className="size-3 text-white" />
                      </span>
                      <span className="min-w-0 flex-1 truncate font-mono text-xs" title={n.label}>
                        {n.label}
                      </span>
                      {n.active_agents.length > 0 && (
                        <span className="size-2 shrink-0 rounded-full bg-amber-500 ring-2 ring-amber-500/30" />
                      )}
                      {cross !== "none" && (
                        <span
                          className={cn(
                            "shrink-0 text-xs font-bold",
                            cross === "red" ? "text-red-600 dark:text-red-400" : "text-slate-900 dark:text-slate-100",
                          )}
                        >
                          {CROSS_CHAR}
                        </span>
                      )}
                    </button>
                  );
                })}
              </div>
            </ScrollArea>
            <div className="border-t p-3">
              <Button className="w-full" variant="outline" onClick={() => onShowMore(fold.groupId)}>
                {t("showMore", { step: FOLD_STEP })}
              </Button>
            </div>
          </>
        )}
      </SheetContent>
    </Sheet>
  );
}

// ---------------------------------------------------------------------------
// AttackGraph
// ---------------------------------------------------------------------------
export function AttackGraph({
  snapshot,
  pulseIds,
  onRefresh,
  loading,
}: {
  snapshot: AttackMapSnapshot | null;
  pulseIds: number[];
  onRefresh: () => void;
  loading: boolean;
}) {
  const t = useTranslations("live.graph");
  const [selectedAsset, setSelectedAsset] = React.useState<number | null>(null);
  const [selectedFoldId, setSelectedFoldId] = React.useState<string | null>(null);
  const [expanded, setExpanded] = React.useState<Map<string, number>>(new Map());
  // Severity heatmap replaces host colors with a finding-count red gradient.
  const [heatmapMode, setHeatmapMode] = React.useState(false);
  // Target search: raw input settles into searchQuery after a short debounce.
  const [searchInput, setSearchInput] = React.useState("");
  const [searchQuery, setSearchQuery] = React.useState("");
  React.useEffect(() => {
    const id = setTimeout(() => setSearchQuery(searchInput.trim()), SEARCH_DEBOUNCE_MS);
    return () => clearTimeout(id);
  }, [searchInput]);

  // asset_ids matching the active query (label / host / company, contains, CI).
  const matches = React.useMemo(() => {
    const q = searchQuery.toLowerCase();
    if (!q || !snapshot) return null;
    const set = new Set<number>();
    for (const tg of snapshot.targets ?? []) {
      if (
        tg.label.toLowerCase().includes(q) ||
        tg.host.toLowerCase().includes(q) ||
        (tg.company ?? "").toLowerCase().includes(q)
      ) {
        set.add(tg.asset_id);
      }
    }
    return set;
  }, [searchQuery, snapshot]);

  const kindLabel = React.useCallback((kind: string) => (t.has(`kind.${kind}`) ? t(`kind.${kind}`) : kind), [t]);
  const moreLabel = React.useCallback(
    (count: number, kind: string) => t("moreCount", { count, kind: kindLabel(kind) }),
    [t, kindLabel],
  );

  const containerRef = React.useRef<HTMLDivElement>(null);
  const graphRef = React.useRef<G6Graph | null>(null);
  // The click handler resolves node id -> render node outside its closure (G6 event ref pattern).
  const renderMapRef = React.useRef<Map<string, RenderNode>>(new Map());
  const gDataRef = React.useRef<GraphDataShape>({ nodes: [], edges: [] });
  // Latest pulse set, read when (re)building the full graph data.
  const pulsesRef = React.useRef<ReadonlySet<number>>(new Set());

  const { renderNodes, edges } = React.useMemo(
    () => (snapshot ? computeVisible(snapshot.targets ?? [], expanded) : { renderNodes: [], edges: [] }),
    [snapshot, expanded],
  );

  const data = React.useMemo(
    () => ({
      nodes: toG6Nodes(renderNodes, pulsesRef.current, moreLabel, { heatmap: heatmapMode, matches }),
      edges,
    }),
    [renderNodes, edges, moreLabel, heatmapMode, matches],
  );
  gDataRef.current = data;
  const rmap = new Map<string, RenderNode>();
  for (const rn of renderNodes) rmap.set(rn.key, rn);
  renderMapRef.current = rmap;

  // Structure signature: rebuild the graph + re-run the layout only when the
  // node/edge set or attack-state marks change, so polling does not cause
  // needless jitter.
  const sig = React.useMemo(
    () =>
      `${data.nodes
        .map((n) => `${n.id}:${n.size}:${n.active ? 1 : 0}:${n.cross}`)
        .sort()
        .join(",")}|${data.edges.length}`,
    [data],
  );

  const applyData = React.useCallback(() => {
    const graph = graphRef.current;
    if (!graph || graph.destroyed) return;
    graph.setData(gDataRef.current);
    // render() runs the d3-force layout asynchronously; a teardown race can make
    // it throw on an already-cleared context — swallow that (same as coverage graph).
    void graph.render().catch((err) => {
      if (!graph.destroyed) console.error("[attack-graph] render:", err);
    });
  }, []);

  // Create the graph once. Dynamic import keeps @antv/g6 (window-dependent) out of
  // the static-export prerender.
  React.useEffect(() => {
    let destroyed = false;
    let graph: G6Graph | null = null;
    void (async () => {
      const { Graph } = await import("@antv/g6");
      if (destroyed || !containerRef.current) return;
      graph = new Graph({
        container: containerRef.current,
        autoResize: true,
        autoFit: "view",
        background: "#f0f2f7",
        node: {
          style: {
            size: (d: unknown) => nd(d).size,
            fill: (d: unknown) => nd(d).fill,
            // Untested targets render faded so tested coverage reads at a glance;
            // search hits/dims override (nodeFillOpacity).
            fillOpacity: (d: unknown) => nodeFillOpacity(nd(d)),
            stroke: (d: unknown) => nodeStroke(nd(d)),
            lineWidth: (d: unknown) => nodeLineWidth(nd(d)),
            lineDash: (d: unknown) => (nd(d).fold ? [3, 3] : [0]),
            // Under attack: a halo ring in the target's own host color at 30%
            // opacity (the halo stroke straddles the node outline, so only the
            // outer half shows as a colored ring). Stays host-colored in heatmap
            // mode — the ring encodes attack state, not severity.
            halo: (d: unknown) => nd(d).active,
            haloFill: "transparent",
            haloStroke: (d: unknown) => nd(d).hostFill,
            haloStrokeOpacity: 0.3,
            haloLineWidth: (d: unknown) => Math.max(10, nd(d).size * 0.4),
            // Per-kind lucide icon (white data URI), same as the coverage graph.
            iconSrc: (d: unknown) => nd(d).icon,
            iconWidth: (d: unknown) => Math.max(12, nd(d).size * 0.55),
            iconHeight: (d: unknown) => Math.max(12, nd(d).size * 0.55),
            // Attack-result overlay: black ✕ (attacked, no findings) / red ✕ (compromised).
            badges: (d: unknown) => crossBadges(nd(d)),
            labelText: (d: unknown) => nd(d).lbl,
            labelFontSize: 10,
            labelPlacement: "bottom",
            labelFill: "#475569",
            labelBackground: true,
            labelBackgroundFill: "rgba(255,255,255,0.75)",
            labelBackgroundRadius: 3,
            labelPadding: [1, 3],
          },
        },
        edge: {
          style: { stroke: "#cbd5e1", lineWidth: 1, endArrow: false },
        },
        layout: {
          type: "d3-force",
          // Active nodes carry a halo; give them a little more personal space.
          collide: { radius: (d: unknown) => (nd(d).size ? nd(d).size : 20) + (nd(d).active ? 16 : 8) },
          link: {
            distance: (edge: unknown) => {
              // Hubs sit farther out; fold nodes tuck in close. edge.source may be
              // an id or an already-resolved node.
              const s = (edge as { source: string | { id?: string } }).source;
              const srcId = typeof s === "string" ? s : (s?.id ?? "");
              const rn = renderMapRef.current.get(srcId);
              if (rn?.hub) return 110;
              if (rn?.fold) return 60;
              return 90;
            },
          },
          manyBody: { strength: (d: unknown) => chargeStrength(nd(d)) },
        },
        behaviors: ["drag-element-force", "drag-canvas", "zoom-canvas"],
      });
      graph.on("node:click", (evt: unknown) => {
        const id = (evt as { target?: { id?: string } }).target?.id;
        if (!id) return;
        const rn = renderMapRef.current.get(id);
        if (!rn || rn.hub) return;
        if (rn.fold) setSelectedFoldId(rn.key);
        else setSelectedAsset(rn.node.asset_id);
      });
      graphRef.current = graph;
      applyData();
    })();
    return () => {
      destroyed = true;
      try {
        graph?.stopLayout();
      } catch {
        /* The graph may not be built yet, or its layout context is already gone */
      }
      graph?.destroy();
      graphRef.current = null;
    };
  }, [applyData]);

  // Node/edge set changed -> re-apply data + layout. sig acts only as the
  // re-layout trigger (applyData reads gDataRef).
  // biome-ignore lint/correctness/useExhaustiveDependencies: sig is a deliberate re-layout trigger dependency
  React.useEffect(() => {
    applyData();
  }, [sig, applyData]);

  // tool_use pulses are applied incrementally (updateNodeData + draw) so the
  // force layout does not re-run and the graph does not jitter on every event.
  const prevPulseRef = React.useRef<ReadonlySet<number>>(new Set());
  React.useEffect(() => {
    const next = new Set(pulseIds);
    pulsesRef.current = next;
    const prev = prevPulseRef.current;
    prevPulseRef.current = next;

    const graph = graphRef.current;
    if (!graph || graph.destroyed) return;
    const updates: { id: string; pulsing: boolean }[] = [];
    for (const id of next) if (!prev.has(id)) updates.push({ id: targetNodeId(id), pulsing: true });
    for (const id of prev) if (!next.has(id)) updates.push({ id: targetNodeId(id), pulsing: false });
    if (updates.length === 0) return;
    // Only touch nodes present in the current data (updating an unknown id would create it).
    const known = new Set(gDataRef.current.nodes.map((n) => n.id));
    graph.updateNodeData(updates.filter((u) => known.has(u.id)));
    void graph.draw().catch(() => {
      /* Teardown race: the next pulse effect or full render re-applies state */
    });
  }, [pulseIds]);

  // Heatmap toggle / search restyles are applied incrementally (updateNodeData +
  // draw, same as pulses) so the force layout does not re-run and nodes keep
  // their positions while toggling or typing.
  const restyleKey = `${heatmapMode ? 1 : 0}|${searchQuery}`;
  // biome-ignore lint/correctness/useExhaustiveDependencies: restyleKey is a deliberate restyle trigger dependency
  React.useEffect(() => {
    const graph = graphRef.current;
    if (!graph || graph.destroyed) return;
    graph.updateNodeData(
      gDataRef.current.nodes.map((n) => ({
        id: n.id,
        fill: n.fill,
        searchHit: n.searchHit,
        searchDim: n.searchDim,
      })),
    );
    void graph.draw().catch(() => {
      /* Teardown race: the next restyle or full render re-applies state */
    });
  }, [restyleKey]);

  const selected =
    selectedAsset != null ? ((snapshot?.targets ?? []).find((tg) => tg.asset_id === selectedAsset) ?? null) : null;
  React.useEffect(() => {
    if (selectedAsset != null && !selected) setSelectedAsset(null);
  }, [selectedAsset, selected]);

  const selectedFold =
    selectedFoldId != null
      ? ((renderNodes.find((n) => n.fold && n.key === selectedFoldId) as FoldNode | undefined) ?? null)
      : null;
  React.useEffect(() => {
    if (selectedFoldId != null && !selectedFold) setSelectedFoldId(null);
  }, [selectedFoldId, selectedFold]);

  const showMore = React.useCallback((groupId: string) => {
    setExpanded((prev) => {
      const m = new Map(prev);
      m.set(groupId, (m.get(groupId) ?? FOLD_LIMIT) + FOLD_STEP);
      return m;
    });
  }, []);

  const targetCount = snapshot?.targets?.length ?? 0;
  const activeCount = (snapshot?.targets ?? []).filter((tg) => tg.active_agents.length > 0).length;
  const compromisedCount = (snapshot?.targets ?? []).filter((tg) => tg.finding_count > 0).length;

  return (
    <Card className="p-0">
      <CardContent className="p-0">
        <div className="relative h-full min-h-[480px] w-full overflow-hidden rounded-xl">
          <div ref={containerRef} className="h-full w-full" />

          {/* Legend + controls + refresh (overlay) */}
          <div className="bg-card/95 pointer-events-auto absolute top-3 left-3 flex max-w-[340px] flex-col gap-2.5 rounded-lg border p-3 text-xs shadow-sm backdrop-blur">
            {/* Target search: hits keep full opacity + yellow ring, misses dim out */}
            <div className="flex items-center gap-2">
              <div className="relative min-w-0 flex-1">
                <Search className="text-muted-foreground pointer-events-none absolute top-1/2 left-2 size-3.5 -translate-y-1/2" />
                <Input
                  type="text"
                  value={searchInput}
                  onChange={(e) => setSearchInput(e.target.value)}
                  placeholder={t("searchPlaceholder")}
                  aria-label={t("searchPlaceholder")}
                  className="h-7 border-input bg-background pr-7 pl-7 text-xs dark:bg-input/30"
                />
                {searchInput !== "" && (
                  <button
                    type="button"
                    onClick={() => setSearchInput("")}
                    title={t("searchClear")}
                    aria-label={t("searchClear")}
                    className="text-muted-foreground hover:text-foreground absolute top-1/2 right-1.5 -translate-y-1/2 rounded-sm p-0.5"
                  >
                    <X className="size-3.5" />
                  </button>
                )}
              </div>
              {matches != null && (
                <span className="text-muted-foreground shrink-0 whitespace-nowrap tabular-nums">
                  {t("searchMatchCount", { count: matches.size })}
                </span>
              )}
            </div>
            <div className="flex items-center justify-between gap-3">
              <span className="text-muted-foreground">
                {targetCount > 0 ? (
                  <>
                    {t("targets")} <span className="text-foreground font-semibold tabular-nums">{targetCount}</span>
                    {" · "}
                    {t("underAttack")}{" "}
                    <span className="font-semibold text-amber-600 tabular-nums dark:text-amber-400">{activeCount}</span>
                    {" · "}
                    {t("compromised")}{" "}
                    <span className="font-semibold text-red-600 tabular-nums dark:text-red-400">
                      {compromisedCount}
                    </span>
                  </>
                ) : (
                  t(loading ? "loading" : "empty")
                )}
              </span>
              <span className="flex shrink-0 items-center gap-1">
                <Button
                  variant={heatmapMode ? "secondary" : "outline"}
                  size="xs"
                  onClick={() => setHeatmapMode((v) => !v)}
                  title={t("heatmap")}
                  aria-pressed={heatmapMode}
                >
                  <Flame />
                  {t("heatmap")}
                </Button>
                <Button variant="ghost" size="icon" className="size-6" onClick={onRefresh} title={t("refresh")}>
                  <RefreshCw className={cn("size-3.5", loading && "animate-spin")} />
                </Button>
              </span>
            </div>
            <div className="text-muted-foreground flex flex-wrap gap-x-3 gap-y-1.5">
              <span className="inline-flex items-center gap-1.5">
                <span className="size-3 rounded-full bg-indigo-500 shadow-[0_0_0_3px_rgba(99,102,241,0.3)]" />{" "}
                {t("legendActive")}
              </span>
              <span className="inline-flex items-center gap-1">
                <span className="size-3 rounded-full bg-neutral-400" />
                <span className="flex size-3 items-center justify-center rounded-full bg-slate-900 text-[8px] leading-none font-bold text-white">
                  {CROSS_CHAR}
                </span>
                {t("legendAttacked")}
              </span>
              <span className="inline-flex items-center gap-1">
                <span className="size-3 rounded-full bg-neutral-400" />
                <span className="flex size-3 items-center justify-center rounded-full bg-red-600 text-[8px] leading-none font-bold text-white">
                  {CROSS_CHAR}
                </span>
                {t("legendCompromised")}
              </span>
              <span className="inline-flex items-center gap-1.5">
                <span className="size-3 rounded-full bg-neutral-400 opacity-45" /> {t("legendUntested")}
              </span>
              <span className="inline-flex items-center gap-1.5">
                <span className="size-3 rounded-full bg-slate-500" /> {t("legendCompany")}
              </span>
            </div>
            <p className="text-muted-foreground/80 border-border/60 border-t pt-2 leading-relaxed">{t("hint")}</p>
          </div>
        </div>
      </CardContent>
      <TargetSheet
        target={selected}
        agents={snapshot?.agents ?? []}
        tasks={snapshot?.tasks ?? []}
        onOpenChange={(o) => !o && setSelectedAsset(null)}
      />
      <FoldSheet
        fold={selectedFold}
        onOpenChange={(o) => !o && setSelectedFoldId(null)}
        onShowMore={showMore}
        onPick={(n) => {
          setSelectedFoldId(null);
          setSelectedAsset(n.asset_id);
        }}
      />
    </Card>
  );
}
