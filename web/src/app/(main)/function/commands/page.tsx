"use client";

import * as React from "react";

import {
  BarChart3Icon,
  ChevronLeftIcon,
  ChevronRightIcon,
  ClipboardCopyIcon,
  GlobeIcon,
  Loader2Icon,
  SearchIcon,
  TerminalIcon,
  XIcon,
} from "lucide-react";
import { useTranslations } from "next-intl";
import { toast } from "sonner";

import { StatusBadge } from "@/components/status-badge";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Kbd } from "@/components/ui/kbd";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { getDateLocale } from "@/i18n/datetime";
import { api } from "@/lib/api";
import type { CommandContext, CommandRecord, ToolStat } from "@/lib/types";
import { cn } from "@/lib/utils";

function fmtTime(ts: string) {
  return new Date(ts).toLocaleString(getDateLocale(), {
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
  });
}

// toolInput renders a tool's raw input for display. Bash's {"command":"..."} is
// unwrapped to the bare command; other tools show their pretty-printed JSON args.
function toolInput(raw: string): string {
  try {
    const obj = JSON.parse(raw);
    if (obj && typeof obj.command === "string") return obj.command;
    return JSON.stringify(obj, null, 2);
  } catch {
    /* not JSON */
  }
  return raw;
}

// truncate clips a string to maxLen characters.
function truncate(s: string, maxLen: number): string {
  const first = s.split("\n")[0]; // single-line preview
  if (first.length <= maxLen) return first;
  return first.slice(0, maxLen) + "…";
}

// trafficStatusClass colors an HTTP status code: 4xx/5xx red, 3xx amber, else muted.
function trafficStatusClass(status: number): string {
  if (status >= 400) return "text-red-600 dark:text-red-400";
  if (status >= 300) return "text-amber-600 dark:text-amber-400";
  return "text-muted-foreground";
}

const PAGE_SIZES = [25, 50, 100];
const CMD_MAX_LEN = 80;
// Debounce for the free-text filters: refresh the list while typing, not per keystroke.
const SEARCH_DEBOUNCE_MS = 300;
// Cap on the datalist suggestions for the target/endpoint filter.
const TARGET_SUGGESTION_CAP = 50;

// Sentinel for "no filter" in the Select-based filters (Radix Select cannot carry an empty value).
const FILTER_ALL = "all";
type ErrorFilter = "all" | "errors" | "success";
// Error-state filter → is_error query param (undefined = both outcomes included).
const ERROR_PARAM: Record<ErrorFilter, string | undefined> = {
  all: undefined,
  errors: "true",
  success: "false",
};

// Time-window quick filters → the `since` query param (RFC3339, resolved at fetch
// time so each page load re-anchors the window to "now").
const SINCE_OPTIONS = [
  { value: "5m", minutes: 5, labelKey: "last5m" },
  { value: "15m", minutes: 15, labelKey: "last15m" },
  { value: "1h", minutes: 60, labelKey: "last1h" },
] as const;
type SinceFilter = (typeof SINCE_OPTIONS)[number]["value"] | "";

// Patterns for the values the target/endpoint filter cares about: absolute URLs,
// IPv4 addresses, and bare hostnames. matchAll clones the regex, so the shared
// /g objects keep no lastIndex state between calls.
const TARGET_PATTERNS = [
  /https?:\/\/[^\s"'\\,)\]}]+/g,
  /\b\d{1,3}(?:\.\d{1,3}){3}\b/g,
  /\b(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,}\b/gi,
];

// extractTargets collects URLs / IPs / hostnames from the loaded tool inputs,
// ranked by how often they appear, so the target filter can offer the values
// actually present in the data instead of a hardcoded list.
function extractTargets(commands: CommandRecord[]): string[] {
  const counts = new Map<string, number>();
  for (const c of commands) {
    const raw = c.command;
    for (const re of TARGET_PATTERNS) {
      for (const m of raw.matchAll(re)) {
        if (m[0].length >= 4) counts.set(m[0], (counts.get(m[0]) ?? 0) + 1);
      }
    }
  }
  return [...counts.entries()]
    .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
    .slice(0, TARGET_SUGGESTION_CAP)
    .map(([value]) => value);
}

// FilterChip is one quick-filter pill above the table. Active chips invert to the
// primary look; clicking an active chip clears it.
function FilterChip({
  active,
  onClick,
  children,
}: {
  active: boolean;
  onClick: () => void;
  children: React.ReactNode;
}) {
  return (
    <Button
      type="button"
      variant={active ? "default" : "outline"}
      size="sm"
      aria-pressed={active}
      onClick={onClick}
      className="h-7 rounded-full px-2.5 text-xs"
    >
      {children}
    </Button>
  );
}

export default function CommandsPage() {
  const t = useTranslations("commands");
  const tp = useTranslations("pagination");
  const [page, setPage] = React.useState(0);
  const [size, setSize] = React.useState(50);
  const [query, setQuery] = React.useState("");
  const [queryQ, setQueryQ] = React.useState("");
  const [target, setTarget] = React.useState("");
  const [targetQ, setTargetQ] = React.useState("");
  const [taskFilter, setTaskFilter] = React.useState("");
  const [toolFilter, setToolFilter] = React.useState("");
  const [workerFilter, setWorkerFilter] = React.useState("");
  const [errorFilter, setErrorFilter] = React.useState<ErrorFilter>("all");
  const [sinceFilter, setSinceFilter] = React.useState<SinceFilter>("");

  const [commands, setCommands] = React.useState<CommandRecord[]>([]);
  const [total, setTotal] = React.useState(0);
  const [loading, setLoading] = React.useState(false);

  // Filter dropdown options. Tool names come from the stats aggregation (fetched once on mount);
  // worker names and task ids accumulate from every loaded page so previously seen
  // values stay selectable. toolRank keeps the stats' by-usage order for the quick chips.
  const [toolOptions, setToolOptions] = React.useState<string[]>([]);
  const [toolRank, setToolRank] = React.useState<string[]>([]);
  const [workerOptions, setWorkerOptions] = React.useState<string[]>([]);
  const [taskOptions, setTaskOptions] = React.useState<number[]>([]);

  // Per-tool call counts. Fetched only when the dialog opens (it costs an extra aggregation query, so we do not pay it on every page turn).
  const [statsOpen, setStatsOpen] = React.useState(false);
  const [stats, setStats] = React.useState<ToolStat[]>([]);
  const [statsLoading, setStatsLoading] = React.useState(false);

  // Selected execution is rendered in a right-side detail sheet.
  const [selected, setSelected] = React.useState<CommandRecord | null>(null);
  // Attack context (intent / task / assets / findings / traffic) for the selected execution.
  const [ctx, setCtx] = React.useState<CommandContext | null>(null);
  const [ctxLoading, setCtxLoading] = React.useState(false);

  // Search box focus target for the Cmd/Ctrl+K shortcut (+ platform detection for the hint).
  const searchRef = React.useRef<HTMLInputElement>(null);
  const [isMac, setIsMac] = React.useState(false);

  // Debounce the free-text filters: keyword search and target/endpoint.
  React.useEffect(() => {
    const t = setTimeout(() => setQueryQ(query.trim()), SEARCH_DEBOUNCE_MS);
    return () => clearTimeout(t);
  }, [query]);
  React.useEffect(() => {
    const t = setTimeout(() => setTargetQ(target.trim().toLowerCase()), SEARCH_DEBOUNCE_MS);
    return () => clearTimeout(t);
  }, [target]);

  // Cmd+K / Ctrl+K focuses (and selects) the search box from anywhere on the page.
  React.useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        searchRef.current?.focus();
        searchRef.current?.select();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  React.useEffect(() => {
    setIsMac(typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform));
  }, []);

  // Reset page on filter change.
  // biome-ignore lint/correctness/useExhaustiveDependencies: every filter change intentionally resets pagination.
  React.useEffect(() => {
    setPage(0);
  }, [queryQ, taskFilter, toolFilter, workerFilter, errorFilter, sinceFilter, size]);

  // Load data.
  React.useEffect(() => {
    let alive = true;
    setLoading(true);
    const sinceOption = SINCE_OPTIONS.find((o) => o.value === sinceFilter);
    const since = sinceOption ? new Date(Date.now() - sinceOption.minutes * 60_000).toISOString() : undefined;
    api
      .commands({
        task: taskFilter || undefined,
        q: queryQ || undefined,
        tool: toolFilter || undefined,
        worker: workerFilter || undefined,
        is_error: ERROR_PARAM[errorFilter],
        since,
        page,
        size,
      })
      .then((r) => {
        if (!alive) return;
        setCommands(r.commands ?? []);
        setTotal(r.total ?? 0);
        setWorkerOptions((prev) => {
          const names = new Set(prev);
          for (const c of r.commands ?? []) if (c.worker) names.add(c.worker);
          return [...names].sort();
        });
        setTaskOptions((prev) => {
          const ids = new Set(prev);
          for (const c of r.commands ?? []) ids.add(c.exploration_id);
          return [...ids].sort((a, b) => b - a); // newest task first
        });
      })
      .catch(() => {
        if (!alive) return;
        setCommands([]);
        setTotal(0);
      })
      .finally(() => alive && setLoading(false));
    return () => {
      alive = false;
    };
  }, [page, size, queryQ, taskFilter, toolFilter, workerFilter, errorFilter, sinceFilter]);

  // Tool filter options: same aggregation as the stats dialog, fetched once without filters.
  React.useEffect(() => {
    let alive = true;
    api
      .commandStats()
      .then((r) => {
        if (!alive) return;
        // Stats come back ordered by call count; keep that order for the quick
        // chips and an alphabetical copy for the dropdown.
        const ranked = (r.stats ?? [])
          .map((s) => s.tool)
          .filter(Boolean)
          .filter((name, i, arr) => arr.indexOf(name) === i);
        setToolRank(ranked);
        setToolOptions([...ranked].sort());
      })
      .catch(() => {
        /* tool list unavailable; the dropdown keeps just the "all" default */
      });
    return () => {
      alive = false;
    };
  }, []);

  // Stats follow the filter conditions and target the same set of records the table shows (but without pagination).
  React.useEffect(() => {
    if (!statsOpen) return;
    let alive = true;
    setStatsLoading(true);
    api
      .commandStats({
        task: taskFilter || undefined,
        q: queryQ || undefined,
        tool: toolFilter || undefined,
        worker: workerFilter || undefined,
      })
      .then((r) => alive && setStats(r.stats ?? []))
      .catch(() => alive && setStats([]))
      .finally(() => alive && setStatsLoading(false));
    return () => {
      alive = false;
    };
  }, [statsOpen, queryQ, taskFilter, toolFilter, workerFilter]);

  // Attack context for the selected execution (intent, task, assets, findings, traffic).
  React.useEffect(() => {
    if (!selected) return;
    let alive = true;
    setCtx(null);
    setCtxLoading(true);
    api
      .commandContext(selected.id)
      .then((r) => alive && setCtx(r))
      .catch(() => alive && setCtx(null))
      .finally(() => alive && setCtxLoading(false));
    return () => {
      alive = false;
    };
  }, [selected]);

  // The target/endpoint filter runs client-side over the loaded page: the server's
  // single `q` param is already the keyword search (tool name + input ILIKE), and
  // compound "keyword AND target" matching would need a backend change.
  const visible = React.useMemo(
    () => (targetQ ? commands.filter((c) => c.command.toLowerCase().includes(targetQ)) : commands),
    [commands, targetQ],
  );
  const targetOptions = React.useMemo(() => extractTargets(commands), [commands]);

  const statsTotal = stats.reduce((n, s) => n + s.total, 0);
  const statsErrors = stats.reduce((n, s) => n + s.errors, 0);
  const statsMax = stats.reduce((n, s) => Math.max(n, s.total), 0);
  const totalPages = Math.max(1, Math.ceil(total / size));
  const rangeStart = total === 0 ? 0 : page * size + 1;
  const rangeEnd = page * size + commands.length;
  // True once the context payload carries any attribution at all (false while loading, on fetch failure, or when empty).
  const ctxHasAny =
    !!ctx && (!!ctx.intent || !!ctx.task || ctx.assets.length > 0 || ctx.findings.length > 0 || ctx.traffic.length > 0);

  // copyJson puts the currently visible rows on the clipboard as pretty-printed JSON.
  const copyJson = async () => {
    try {
      await navigator.clipboard.writeText(JSON.stringify(visible, null, 2));
      toast.success(t("copiedJson", { count: visible.length }));
    } catch {
      toast.error(t("copyFailed"));
    }
  };

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-4">
      {/* Header */}
      <div className="flex items-center justify-between gap-4">
        <div className="flex items-center gap-2">
          <TerminalIcon className="h-5 w-5 text-muted-foreground" />
          <h1 className="text-xl font-semibold tracking-tight">{t("title")}</h1>
          <Badge variant="secondary">{total}</Badge>
        </div>
      </div>

      {/* Search row: keyword search + target/endpoint filter + export */}
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative min-w-0 max-w-2xl flex-[2_1_16rem]">
          <SearchIcon className="absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            ref={searchRef}
            type="text"
            aria-label={t("searchLabel")}
            placeholder={t("searchPlaceholder")}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            className="h-9 pr-8 pl-9"
          />
          {query !== "" ? (
            <button
              type="button"
              aria-label={t("searchClear")}
              onClick={() => {
                setQuery("");
                searchRef.current?.focus();
              }}
              className="absolute top-1/2 right-2 -translate-y-1/2 rounded-sm p-1 text-muted-foreground transition-colors hover:text-foreground"
            >
              <XIcon className="size-3.5" />
            </button>
          ) : (
            <span className="pointer-events-none absolute top-1/2 right-2.5 flex -translate-y-1/2 items-center gap-1 text-muted-foreground">
              <Kbd>{isMac ? "⌘" : "Ctrl"}</Kbd>
              <Kbd>K</Kbd>
            </span>
          )}
        </div>
        <div className="relative w-60">
          <GlobeIcon className="absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            aria-label={t("targetLabel")}
            placeholder={t("targetPlaceholder")}
            list="command-target-options"
            value={target}
            onChange={(e) => setTarget(e.target.value)}
            className="h-9 pr-8 pl-9"
          />
          {target !== "" && (
            <button
              type="button"
              aria-label={t("targetClear")}
              onClick={() => setTarget("")}
              className="absolute top-1/2 right-2 -translate-y-1/2 rounded-sm p-1 text-muted-foreground transition-colors hover:text-foreground"
            >
              <XIcon className="size-3.5" />
            </button>
          )}
        </div>
        <datalist id="command-target-options">
          {targetOptions.map((value) => (
            <option key={value} value={value} />
          ))}
        </datalist>
        <Tooltip>
          <TooltipTrigger asChild>
            <Button variant="outline" size="sm" className="ml-auto h-9" onClick={copyJson}>
              <ClipboardCopyIcon className="size-4" />
              {t("copyJson")}
            </Button>
          </TooltipTrigger>
          <TooltipContent>{t("copyJsonHint")}</TooltipContent>
        </Tooltip>
      </div>

      {/* Quick filter chips + result count */}
      <div className="flex flex-wrap items-center gap-1.5">
        <span className="mr-1 text-xs font-medium text-muted-foreground">{t("quickFilters")}</span>
        <FilterChip
          active={errorFilter === "errors"}
          onClick={() => setErrorFilter(errorFilter === "errors" ? "all" : "errors")}
        >
          {t("errorOnly")}
        </FilterChip>
        {SINCE_OPTIONS.map((o) => (
          <FilterChip
            key={o.value}
            active={sinceFilter === o.value}
            onClick={() => setSinceFilter(sinceFilter === o.value ? "" : o.value)}
          >
            {t(o.labelKey)}
          </FilterChip>
        ))}
        {toolRank.slice(0, 4).map((tool) => (
          <FilterChip
            key={tool}
            active={toolFilter === tool}
            onClick={() => setToolFilter(toolFilter === tool ? "" : tool)}
          >
            {t("toolOnly", { tool })}
          </FilterChip>
        ))}
        <span className="ml-auto text-xs text-muted-foreground tabular-nums">
          {t("resultCount", { shown: visible.length, total })}
        </span>
      </div>

      {/* Toolbar */}
      <div className="flex flex-wrap items-center gap-2">
        <Select value={taskFilter || FILTER_ALL} onValueChange={(v) => setTaskFilter(v === FILTER_ALL ? "" : v)}>
          <SelectTrigger size="sm" className="w-36">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={FILTER_ALL}>{t("filterAllTasks")}</SelectItem>
            {taskOptions.map((id) => (
              <SelectItem key={id} value={String(id)}>
                {t("ctxTaskRef", { id })}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Select value={toolFilter || FILTER_ALL} onValueChange={(v) => setToolFilter(v === FILTER_ALL ? "" : v)}>
          <SelectTrigger size="sm" className="w-44">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={FILTER_ALL}>{t("filterAllTools")}</SelectItem>
            {toolOptions.map((name) => (
              <SelectItem key={name} value={name}>
                {name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Select value={workerFilter || FILTER_ALL} onValueChange={(v) => setWorkerFilter(v === FILTER_ALL ? "" : v)}>
          <SelectTrigger size="sm" className="w-40">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={FILTER_ALL}>{t("filterAllWorkers")}</SelectItem>
            {workerOptions.map((name) => (
              <SelectItem key={name} value={name}>
                {name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Select value={errorFilter} onValueChange={(v) => setErrorFilter(v as ErrorFilter)}>
          <SelectTrigger size="sm" className="w-36">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">{t("errorAll")}</SelectItem>
            <SelectItem value="errors">{t("errorOnly")}</SelectItem>
            <SelectItem value="success">{t("successOnly")}</SelectItem>
          </SelectContent>
        </Select>
        <Select value={String(size)} onValueChange={(v) => setSize(Number(v))}>
          <SelectTrigger size="sm" className="w-28">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {PAGE_SIZES.map((n) => (
              <SelectItem key={n} value={String(n)}>
                {n}
                {tp("perPage")}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>

        <Button variant="outline" size="sm" className="h-8" onClick={() => setStatsOpen(true)}>
          <BarChart3Icon className="size-4" />
          {t("stats")}
        </Button>

        <div className="ml-auto flex items-center gap-2 text-xs text-muted-foreground">
          <span className="tabular-nums">
            {rangeStart}–{rangeEnd} / {total}
          </span>
          <Button
            variant="outline"
            size="icon"
            className="size-8"
            disabled={page <= 0}
            onClick={() => setPage((p) => Math.max(0, p - 1))}
          >
            <ChevronLeftIcon />
          </Button>
          <span className="tabular-nums">
            {page + 1} / {totalPages}
          </span>
          <Button
            variant="outline"
            size="icon"
            className="size-8"
            disabled={page + 1 >= totalPages}
            onClick={() => setPage((p) => Math.min(totalPages - 1, p + 1))}
          >
            <ChevronRightIcon />
          </Button>
        </div>
      </div>

      {/* History table */}
      <div className="flex h-[calc(100vh-13rem)] min-h-0 flex-col">
        <Card className="flex min-h-0 flex-1 flex-col overflow-hidden py-0">
          <div className="min-h-0 flex-1 overflow-auto">
            <Table>
              <TableHeader className="sticky top-0 z-10 bg-card">
                <TableRow>
                  <TableHead className="w-[130px]">{t("colTime")}</TableHead>
                  <TableHead className="w-[60px]">{t("colTask")}</TableHead>
                  <TableHead className="w-[90px]">Worker</TableHead>
                  <TableHead className="w-[110px]">{t("colTool")}</TableHead>
                  <TableHead>{t("colInput")}</TableHead>
                  <TableHead className="w-[60px]">{t("colStatus")}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {loading && commands.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={6} className="py-12 text-center">
                      <Loader2Icon className="mx-auto h-5 w-5 animate-spin text-muted-foreground" />
                    </TableCell>
                  </TableRow>
                ) : visible.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={6} className="py-12 text-center text-sm text-muted-foreground">
                      {commands.length === 0 ? t("empty") : t("emptyTarget")}
                    </TableCell>
                  </TableRow>
                ) : (
                  visible.map((cmd) => (
                    <TableRow
                      key={cmd.id}
                      className={cn("cursor-pointer", selected?.id === cmd.id && "bg-accent hover:bg-accent")}
                      onClick={() => setSelected(cmd)}
                    >
                      <TableCell className="text-xs text-muted-foreground tabular-nums">
                        {fmtTime(cmd.created_at)}
                      </TableCell>
                      <TableCell className="text-xs font-mono text-muted-foreground">#{cmd.exploration_id}</TableCell>
                      <TableCell>
                        <Badge variant="outline" className="text-xs font-mono">
                          {cmd.worker || "-"}
                        </Badge>
                      </TableCell>
                      <TableCell>
                        <Badge variant="secondary" className="text-xs font-mono">
                          {cmd.tool || "-"}
                        </Badge>
                      </TableCell>
                      <TableCell className="max-w-0">
                        <code className="block truncate font-mono text-xs">
                          {truncate(toolInput(cmd.command), CMD_MAX_LEN)}
                        </code>
                      </TableCell>
                      <TableCell>
                        {cmd.is_error ? (
                          <Badge variant="destructive" className="text-xs">
                            {t("failed")}
                          </Badge>
                        ) : (
                          <Badge variant="secondary" className="text-xs text-emerald-600">
                            {t("success")}
                          </Badge>
                        )}
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </div>
        </Card>
      </div>

      {/* Tool call stats: same record set as the table (same filters, no pagination) */}
      <Dialog open={statsOpen} onOpenChange={setStatsOpen}>
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>{t("statsTitle")}</DialogTitle>
            <DialogDescription>
              {taskFilter || queryQ || toolFilter || workerFilter ? t("statsDescFiltered") : t("statsDescAll")}
              {stats.length > 0 && (
                <>
                  {" · "}
                  <span className="tabular-nums">{stats.length}</span>
                  {t("unitTools")} · <span className="tabular-nums">{statsTotal}</span>
                  {t("unitCalls")}
                  {statsErrors > 0 && (
                    <>
                      {" · "}
                      {t("failed")} <span className="tabular-nums text-red-600 dark:text-red-400">{statsErrors}</span>
                    </>
                  )}
                </>
              )}
            </DialogDescription>
          </DialogHeader>

          {statsLoading && stats.length === 0 ? (
            <div className="py-10 text-center">
              <Loader2Icon className="mx-auto h-5 w-5 animate-spin text-muted-foreground" />
            </div>
          ) : stats.length === 0 ? (
            <div className="py-10 text-center text-sm text-muted-foreground">{t("statsEmpty")}</div>
          ) : (
            <div className="-mr-2 max-h-[55vh] space-y-1 overflow-auto pr-2">
              {stats.map((s) => (
                <div key={s.tool} className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-3 rounded-md p-2">
                  <div className="min-w-0">
                    <div className="flex items-center gap-2">
                      <span className="truncate font-mono text-xs font-medium">{s.tool}</span>
                      {s.errors > 0 && (
                        <span className="text-[11px] tabular-nums text-red-600 dark:text-red-400">
                          {t("failed")} {s.errors}
                        </span>
                      )}
                    </div>
                    <div className="mt-1.5 h-1.5 overflow-hidden rounded-full bg-muted">
                      <div
                        className="h-full rounded-full bg-primary"
                        style={{ width: `${statsMax > 0 ? (s.total / statsMax) * 100 : 0}%` }}
                      />
                    </div>
                  </div>
                  <div className="text-right">
                    <div className="text-xs font-semibold tabular-nums">{s.total}</div>
                    <div className="text-[11px] tabular-nums text-muted-foreground">
                      {statsTotal > 0 ? ((s.total / statsTotal) * 100).toFixed(1) : "0.0"}%
                    </div>
                  </div>
                </div>
              ))}
            </div>
          )}
        </DialogContent>
      </Dialog>

      <Sheet open={selected !== null} onOpenChange={(open) => !open && setSelected(null)}>
        <SheetContent className="w-full! max-w-none! gap-0 p-0 sm:w-[46rem]! sm:max-w-[46rem]!">
          {selected && (
            <>
              <SheetHeader className="border-b px-5 py-4">
                <SheetTitle className="pr-8">{t("detailTitle")}</SheetTitle>
                <SheetDescription>{fmtTime(selected.created_at)}</SheetDescription>
                <div className="flex flex-wrap items-center gap-2 pt-2">
                  <Badge variant="outline" className="text-xs font-mono">
                    #{selected.exploration_id}
                  </Badge>
                  <Badge variant="outline" className="text-xs font-mono">
                    {selected.worker || "-"}
                  </Badge>
                  <Badge variant="secondary" className="text-xs font-mono">
                    {selected.tool || "-"}
                  </Badge>
                  {selected.is_error ? (
                    <Badge variant="destructive" className="text-xs">
                      {t("failed")}
                    </Badge>
                  ) : (
                    <Badge variant="secondary" className="text-xs text-emerald-600">
                      {t("success")}
                    </Badge>
                  )}
                </div>
              </SheetHeader>
              <div className="grid min-h-0 flex-1 grid-rows-[minmax(0,1fr)_minmax(0,1fr)_minmax(0,1.2fr)] divide-y">
                <div className="flex min-h-0 min-w-0 flex-col">
                  <div className="border-b px-5 py-2 text-xs font-medium text-muted-foreground">{t("inputLabel")}</div>
                  <div className="min-h-0 flex-1 overflow-auto">
                    <pre className="p-5 font-mono text-xs break-all whitespace-pre-wrap">
                      {toolInput(selected.command)}
                    </pre>
                  </div>
                </div>
                <div className="flex min-h-0 min-w-0 flex-col">
                  <div className="border-b px-5 py-2 text-xs font-medium text-muted-foreground">{t("outputLabel")}</div>
                  <div className="min-h-0 flex-1 overflow-auto">
                    <pre
                      className={cn(
                        "p-5 font-mono text-xs break-all whitespace-pre-wrap",
                        selected.is_error && "text-red-600 dark:text-red-400",
                      )}
                    >
                      {selected.output || t("emptyOutput")}
                    </pre>
                  </div>
                </div>
                {/* Attack context: intent / task / assets / findings / traffic attribution for this call */}
                <div className="flex min-h-0 min-w-0 flex-col">
                  <div className="border-b px-5 py-2 text-xs font-medium text-muted-foreground">{t("ctxTitle")}</div>
                  <div className="min-h-0 flex-1 overflow-auto px-5 py-4">
                    {ctxLoading && (
                      <div className="py-8 text-center">
                        <Loader2Icon className="mx-auto h-5 w-5 animate-spin text-muted-foreground" />
                      </div>
                    )}
                    {!ctxLoading && !ctxHasAny && <p className="text-sm text-muted-foreground">{t("ctxEmpty")}</p>}
                    {!ctxLoading && ctxHasAny && (
                      <div className="space-y-4">
                        {ctx.intent && (
                          <div>
                            <div className="mb-1.5 text-xs font-medium text-muted-foreground">{t("ctxIntent")}</div>
                            <div className="flex items-start gap-2">
                              <StatusBadge domain="intent" value={ctx.intent.state} className="shrink-0" />
                              <p className="text-sm leading-snug">{ctx.intent.summary}</p>
                            </div>
                          </div>
                        )}
                        {ctx.task && (
                          <div>
                            <div className="mb-1.5 text-xs font-medium text-muted-foreground">{t("ctxTask")}</div>
                            <span className="font-mono text-sm">{t("ctxTaskRef", { id: ctx.task.id })}</span>
                          </div>
                        )}
                        {ctx.assets.length > 0 && (
                          <div>
                            <div className="mb-1.5 text-xs font-medium text-muted-foreground">{t("ctxAssets")}</div>
                            <div className="space-y-1.5">
                              {ctx.assets.map((a) => (
                                <div
                                  key={a.asset_id}
                                  className="flex items-center justify-between gap-2 rounded-md border px-3 py-1.5"
                                >
                                  <span className="min-w-0 truncate text-sm">{a.label}</span>
                                  <Badge variant="outline" className="shrink-0 font-mono text-xs">
                                    {a.type}
                                  </Badge>
                                </div>
                              ))}
                            </div>
                          </div>
                        )}
                        {ctx.findings.length > 0 && (
                          <div>
                            <div className="mb-1.5 text-xs font-medium text-muted-foreground">{t("ctxFindings")}</div>
                            <div className="space-y-1.5">
                              {ctx.findings.map((f) => (
                                <div
                                  key={f.finding_id}
                                  className="flex items-center justify-between gap-2 rounded-md border px-3 py-1.5"
                                >
                                  <span className="min-w-0 truncate text-sm">{f.title}</span>
                                  <StatusBadge domain="severity" value={f.severity} className="shrink-0" />
                                </div>
                              ))}
                            </div>
                          </div>
                        )}
                        {ctx.traffic.length > 0 && (
                          <div>
                            <div className="mb-1.5 text-xs font-medium text-muted-foreground">{t("ctxTraffic")}</div>
                            <div className="space-y-1.5">
                              {ctx.traffic.map((tr) => (
                                <div
                                  key={tr.traffic_id}
                                  className="flex items-center gap-2 rounded-md border px-3 py-1.5"
                                >
                                  <Badge variant="outline" className="shrink-0 font-mono text-xs uppercase">
                                    {tr.method}
                                  </Badge>
                                  <span className="min-w-0 flex-1 truncate font-mono text-xs">{tr.url}</span>
                                  <span
                                    className={cn(
                                      "shrink-0 font-mono text-xs tabular-nums",
                                      trafficStatusClass(tr.status),
                                    )}
                                  >
                                    {tr.status}
                                  </span>
                                </div>
                              ))}
                            </div>
                          </div>
                        )}
                      </div>
                    )}
                  </div>
                </div>
              </div>
            </>
          )}
        </SheetContent>
      </Sheet>
    </div>
  );
}
