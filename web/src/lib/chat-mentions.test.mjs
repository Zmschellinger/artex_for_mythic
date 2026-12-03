import { activeMention, mentionSearch, mentionToken, selectedMentions } from "./chat-mentions.ts";
import assert from "node:assert/strict";
import test from "node:test";

test("mention trigger supports CJK context and cursor placement without hijacking email", () => {
  assert.equal(activeMention("user@example.com", 16), null);
  assert.equal(activeMention("\u5df2\u9009 @[Finding#1 X]", 12), null);
  assert.deepEqual(activeMention("see @Finding more text", 12), { start: 4, end: 12, query: "Finding" });
  assert.equal(activeMention("@Finding\nnext line", 9), null);
});

test("categories, CJK queries, IP and keyword search", () => {
  assert.equal(mentionSearch("").categories.length, 9);
  assert.deepEqual(mentionSearch("\u6f0f").categories, []);
  assert.equal(mentionSearch("Finding").kind, "finding");
  assert.equal(mentionSearch("Finding SQL-injection").query, "SQL-injection");
  assert.equal(mentionSearch("ip 192.0.2.1").kind, "ip");
  assert.equal(mentionSearch("Endpoint GET /api").query, "GET /api");
  assert.equal(mentionSearch("acme.com").kind, "");
});

test("tokens roundtrip labels and removing one reference preserves its neighbors", () => {
  const first = mentionToken({ kind: "finding", id: 12, label: "\u6807\u9898[1]\n\u63cf\u8ff0" });
  const second = mentionToken({ kind: "ip", id: 13, label: "192.0.2.1" });
  const value = `\u5206\u6790 ${first} \u548c ${second}`;
  const selected = selectedMentions(value);
  assert.equal(selected.length, 2);
  assert.equal(selected[0].kind, "finding");
  assert.equal(selected[0].id, "12");
  assert.equal(selected[0].text, "\u6807\u9898(1) \u63cf\u8ff0");
  assert.equal(selected[1].kind, "ip");
  const next = value.slice(0, selected[0].start) + value.slice(selected[0].start + selected[0].token.length);
  assert.equal(selectedMentions(next)[0].token, second);
});
