"use client";

import * as React from "react";

import { useTranslations } from "next-intl";

import { getLocalStorageValue, setLocalStorageValue } from "@/lib/local-storage.client";

// The send/newline key combination for the chat input. A purely frontend preference: stored
// only in localStorage, not on the server, and not synced to the account. Switching browsers
// means configuring it again. See issue #39: 0.3.2 changed Ctrl+Enter-to-send to Enter-to-send,
// and this brings the old key combination back as an option.
export type ChatSendMode = "enter" | "ctrl-enter";

export const CHAT_SEND_MODE_KEY = "artex_chat_send_mode";
export const DEFAULT_CHAT_SEND_MODE: ChatSendMode = "enter";

// Options for the send-mode dropdown on the settings screen. Labels vary by locale, so they
// come from a hook rather than module constants (hardcoding Korean in a pure module breaks the
// zh locale with Korean text). value is a stable identifier, used as-is for the localStorage key and behavior checks.
export function useChatSendModeOptions(): { value: ChatSendMode; label: string }[] {
  const t = useTranslations("chatSendMode.option");
  return [
    { value: "enter", label: t("enter") },
    { value: "ctrl-enter", label: t("ctrlEnter") },
  ];
}

function parseMode(raw: string | null): ChatSendMode {
  return raw === "ctrl-enter" || raw === "enter" ? raw : DEFAULT_CHAT_SEND_MODE;
}

// Subscriber set within the same tab. The localStorage storage event only fires in "other" tabs,
// so after changing the setting in the current tab, emit must notify this tab's inputs too. Otherwise
// a refresh is required for the change to apply.
const listeners = new Set<() => void>();

function subscribe(listener: () => void) {
  listeners.add(listener);
  window.addEventListener("storage", listener);
  return () => {
    listeners.delete(listener);
    window.removeEventListener("storage", listener);
  };
}

// Returns string literals, so Object.is compares them by value and useSyncExternalStore never
// enters an infinite loop.
function getSnapshot(): ChatSendMode {
  return parseMode(getLocalStorageValue(CHAT_SEND_MODE_KEY));
}

// The server has no localStorage, so render the default first; after hydrate, getSnapshot
// corrects the value.
function getServerSnapshot(): ChatSendMode {
  return DEFAULT_CHAT_SEND_MODE;
}

export function useChatSendMode(): ChatSendMode {
  return React.useSyncExternalStore(subscribe, getSnapshot, getServerSnapshot);
}

export function setChatSendMode(mode: ChatSendMode) {
  setLocalStorageValue(CHAT_SEND_MODE_KEY, mode);
  for (const listener of listeners) listener();
}

// shouldSubmitOnKey decides whether a single keypress counts as send.
// isComposing / keyCode 229 mean an IME (Korean, Chinese, etc.) is still composing a character,
// so those must always pass through. Otherwise confirming a character with Enter would send by mistake.
// enter mode excludes only Shift, matching 0.3.2 behavior down to the keystroke (users who never
// changed the setting feel no difference). ctrl-enter mode accepts Ctrl and Cmd (macOS)
// interchangeably.
export function shouldSubmitOnKey(e: React.KeyboardEvent, mode: ChatSendMode): boolean {
  if (e.key !== "Enter") return false;
  if (e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229) return false;
  if (mode === "ctrl-enter") return e.ctrlKey || e.metaKey;
  return !e.shiftKey;
}
