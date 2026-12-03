import { useCallback, useEffect, useMemo, useState } from "react";

import { useTranslations } from "next-intl";

import { api } from "@/lib/api";
import type { Agent } from "@/lib/types";

// Names, descriptions, and prompt variable labels of built-in agents live in DB seed
// data, so they exist in one language only (builtinAgents in db/db.go, the "vulnerability retest" agent in
// server/finding_retests.go). DB values cannot be kept per language, and the seed is ON CONFLICT DO NOTHING,
// so already-installed instances never pick it up either. The UI therefore looks up translations by key in the message files
// (the builtinAgents namespace of web/messages/{ko,en,zh,es,ja}.json) and
// falls back to the raw DB value when absent. User-created agents always show the DB value.

// retester is seeded into the DB with builtin=false (server FindingRetestAgentKey) but is a
// fixed system-planted key, so it is included in translation. builtin=true agents (goals/planner/
// mainagent/worker/auto/pentest) are filtered out by agent.builtin, so they need not be listed here.
const SYSTEM_SEEDED_AGENT_KEYS = new Set(["retester"]);

function isSystemSeeded(agent: { key: string; builtin?: boolean }): boolean {
  return !!agent.builtin || SYSTEM_SEEDED_AGENT_KEYS.has(agent.key);
}

// reporter is system-planted but editable in the UI (seedReporterAgent in
// server/orchestration.go), so it is translated only while the DB value still matches the seed original. User-edited values are shown as-is.
const EDITABLE_SEEDS: Record<string, { name: string; description: string }> = {
  reporter: {
    name: "Report Writer",
    description:
      "Writes detailed vulnerability reports: automatically triggered when a vulnerability is found, it reviews the evidence and the execution history, writes a Markdown report, and records it on that vulnerability.",
  },
};

// useAgentLabels is a bundle of helpers returning built-in agent names, descriptions,
// and prompt variable labels in the current language. Every display site gets labels through these helpers.
export function useAgentLabels() {
  const t = useTranslations("builtinAgents");

  // Callers use these functions as useMemo/useCallback dependencies (conversation grouping, filter math),
  // so a new bundle is created only when the language (t) changes. A fresh object every render would re-run those computations each time.
  return useMemo(() => {
    // name returns the translated name for built-in agents, otherwise the DB name (agent.name).
    const name = (agent: { key: string; name: string; builtin?: boolean }): string => {
      const translatable = isSystemSeeded(agent) || EDITABLE_SEEDS[agent.key]?.name === agent.name;
      if (translatable && t.has(`${agent.key}.name`)) return t(`${agent.key}.name`);
      return agent.name;
    };

    // description returns the translated description for built-in agents, otherwise the DB
    // description (empty string when absent). The caller still appends the empty-description fallback text as before.
    const description = (agent: { key: string; description?: string; builtin?: boolean }): string => {
      const translatable = isSystemSeeded(agent) || EDITABLE_SEEDS[agent.key]?.description === agent.description;
      if (translatable && t.has(`${agent.key}.description`)) return t(`${agent.key}.description`);
      return agent.description ?? "";
    };

    // nameByKey is the variant used when only a key is at hand (conversation grouping, etc.).
    // It takes a lookup (a function returning the agent); found means translated, missing means the key itself.
    const nameByKey = (
      key: string,
      lookup: (key: string) => { key: string; name: string; builtin?: boolean } | undefined,
    ): string => {
      const agent = lookup(key);
      // biome-ignore lint/nursery/useNullishCoalescing: agents with an empty ("") name must still fall back to the key as before, so || is the intended behavior.
      return (agent && name(agent)) || key;
    };

    // varLabel translates built-in agents' prompt variable labels (e.g. the "overall task goals" label for goals);
    // falls back to the raw DB label when absent.
    const varLabel = (agentKey: string, builtin: boolean, varName: string, fallback: string): string => {
      if ((builtin || SYSTEM_SEEDED_AGENT_KEYS.has(agentKey)) && t.has(`${agentKey}.vars.${varName}`)) {
        return t(`${agentKey}.vars.${varName}`);
      }
      return fallback;
    };

    return { name, description, nameByKey, varLabel };
  }, [t]);
}

// The agent list is only used for key → display-name conversion in several places (approval
// records, etc.), so it is fetched once and shared at module scope. On failure the next call refetches.
let agentListPromise: Promise<Agent[]> | null = null;
function loadAgentList(): Promise<Agent[]> {
  if (!agentListPromise) {
    agentListPromise = api.agents().catch((err) => {
      agentListPromise = null;
      throw err;
    });
  }
  return agentListPromise;
}

// useAgentNameByKey returns a converter for screens holding only a key (conv_agent_key in
// approval/intercept records, etc.). Built-in agents get the current-language name,
// user agents the DB name; keys missing from the list or not yet fetched are shown as-is.
export function useAgentNameByKey(): (key: string) => string {
  const labels = useAgentLabels();
  const [agents, setAgents] = useState<Map<string, Agent>>(() => new Map());
  useEffect(() => {
    let alive = true;
    loadAgentList()
      .then((list) => {
        if (alive) setAgents(new Map(list.map((a) => [a.key, a])));
      })
      .catch(() => {
        // If the list cannot be fetched, show the key as-is (the next mount retries).
      });
    return () => {
      alive = false;
    };
  }, []);
  return useCallback((key: string) => labels.nameByKey(key, (k) => agents.get(k)), [labels, agents]);
}
