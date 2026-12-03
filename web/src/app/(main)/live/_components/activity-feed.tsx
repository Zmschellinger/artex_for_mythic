"use client";

import * as React from "react";

import { useTranslations } from "next-intl";

import { Badge } from "@/components/ui/badge";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import type { Activity } from "@/lib/types";
import { cn } from "@/lib/utils";

// Worker badge colors follow the transcript.tsx workerColor pattern: stable color
// per worker id (work#1..n cycles through the palette; named agents get slot 0).
const WORKER_CLASSES = ["bg-sky-600", "bg-violet-600", "bg-teal-600", "bg-pink-600", "bg-orange-600"];

function workerColor(w: string): string {
  const m = w.match(/(\d+)$/);
  const i = m ? (parseInt(m[1], 10) - 1) % WORKER_CLASSES.length : 0;
  return WORKER_CLASSES[Math.max(0, i)];
}

// Compact event title: tool_use rows show the tool name, everything else its kind.
function kindLabel(a: Activity): string {
  if (a.kind === "tool_use" && a.tool) return a.tool;
  return a.kind;
}

function timeOf(ts: string): string {
  const d = new Date(ts);
  return Number.isNaN(d.getTime()) ? "" : d.toLocaleTimeString("en-US", { hour12: false });
}

// ActivityFeed is the right-hand live tail of the Live screen: every activity
// event from the global SSE stream, newest at the bottom. It auto-follows the
// tail unless the user has scrolled up (stick-to-bottom detection on scroll).
export function ActivityFeed({ events }: { events: Activity[] }) {
  const t = useTranslations("live.activity");
  const listRef = React.useRef<HTMLDivElement>(null);
  const stickRef = React.useRef(true);

  // Follow the tail when new events arrive, but never yank the view while reading history.
  React.useEffect(() => {
    const el = listRef.current;
    if (el && stickRef.current && events.length > 0) el.scrollTop = el.scrollHeight;
  }, [events]);

  function onScroll() {
    const el = listRef.current;
    if (!el) return;
    stickRef.current = el.scrollHeight - el.scrollTop - el.clientHeight < 40;
  }

  return (
    <Card className="flex h-full min-h-0 flex-col gap-0 p-0">
      <CardHeader className="border-b px-4 py-3">
        <CardTitle className="flex items-center gap-1.5 text-xs font-semibold">
          <span className="relative flex size-2">
            <span className="absolute inline-flex h-full w-full animate-ping rounded-full bg-emerald-400 opacity-75" />
            <span className="relative inline-flex size-2 rounded-full bg-emerald-500" />
          </span>
          {t("title")}
        </CardTitle>
      </CardHeader>
      <CardContent className="min-h-0 flex-1 p-0">
        <div ref={listRef} onScroll={onScroll} className="h-full overflow-y-auto px-4 py-2">
          {events.length === 0 ? (
            <div className="flex h-full min-h-32 items-center justify-center text-xs text-muted-foreground">
              {t("empty")}
            </div>
          ) : (
            <div className="flex flex-col gap-1.5">
              {events.map((a) => (
                <div key={`${a.seq}-${a.worker}`} className="flex items-start gap-2 rounded-md px-1 py-1 text-xs">
                  <Badge
                    className={cn(
                      "shrink-0 self-start rounded px-1.5 font-mono text-[9px] text-white",
                      workerColor(a.worker),
                    )}
                  >
                    {a.worker || "?"}
                  </Badge>
                  <div className="min-w-0 flex-1">
                    <div className="flex items-baseline gap-1.5">
                      <span className="truncate font-mono text-[10px] font-medium">{kindLabel(a)}</span>
                      {a.is_error && (
                        <span className="shrink-0 rounded bg-red-500/15 px-1 text-[9px] text-red-500">error</span>
                      )}
                    </div>
                    <div className="mt-0.5 line-clamp-2 break-words text-[10px] leading-snug text-muted-foreground">
                      {a.summary}
                    </div>
                  </div>
                  <span className="shrink-0 pt-0.5 font-mono text-[9px] tabular-nums text-muted-foreground">
                    {timeOf(a.ts)}
                  </span>
                </div>
              ))}
            </div>
          )}
        </div>
      </CardContent>
    </Card>
  );
}
