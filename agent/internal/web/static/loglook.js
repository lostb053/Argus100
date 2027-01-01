"use strict";

/* exported logKinds */

// What the parts of a log line are, whatever program wrote it. The window does the
// same in LogLook.cs, and the app in LogLook.kt. All three are tested with the lines
// in testdata/log-lines.json.

const logWords = (...words) => `\\b(?:${words.map((w) => [...w].map((c) => `[${c.toUpperCase()}${c}]`).join("")).join("|")})\\b`;

const octet = String.raw`(?:25[0-5]|2[0-4]\d|1?\d?\d)`;
const hex = "[0-9a-fA-F]{1,4}";

// In the order in which they count.
const logParts = [
  ["address", String.raw`\bhttps?:\/\/[^\s"'<>|)\]]+`],
  ["time", String.raw`\b\d{4}[-/]\d\d[-/]\d\d(?:[T ]\d\d:\d\d(?::\d\d)?(?:[.,]\d+)?(?:Z|[+-]\d\d:?\d\d)?)?(?!\d)`],
  ["time", String.raw`\b\d\d\/[A-Z][a-z]{2}\/\d{4}:\d\d:\d\d:\d\d(?: [+-]\d{4})?`],
  ["time", String.raw`\b[A-Z][a-z]{2} [ \d]\d \d\d:\d\d:\d\d\b`],
  ["time", String.raw`(?<![\w:.])\d\d?:\d\d:\d\d(?:[.,]\d+)?(?![\w:])`],
  ["address", String.raw`(?<![\w.])(?:${octet}\.){3}${octet}(?::\d{1,5}|\/\d{1,2})?(?!\w|\.\d)`],
  ["address", String.raw`(?<![\w:])(?:${hex}:){3,7}${hex}(?![\w:])`],
  ["address", String.raw`(?<![\w:])(?:${hex}:){1,6}(?::${hex}){1,6}(?![\w:])`],
  ["bad", logWords("error", "err", "fatal", "critical", "crit", "panic", "exception")],
  ["warning", logWords("warn", "warning", "wrn")],
  ["info", logWords("info", "inf", "notice")],
  ["quiet", logWords("debug", "dbg", "trace", "trc", "verbose")],
];
const anyLogPart = new RegExp(logParts.map(([, pattern]) => `(${pattern})`).join("|"), "g");

// logKinds says for each character of the line what it is part of, or "".
function logKinds(line) {
  const kinds = new Array(line.length).fill("");
  // What is known counts between quotation marks as well.
  for (const m of line.matchAll(/"[^"]{1,200}"/g)) kinds.fill("quote", m.index, m.index + m[0].length);
  for (const m of line.matchAll(anyLogPart)) {
    kinds.fill(logParts[m.slice(1).findIndex((g) => g !== undefined)][0], m.index, m.index + m[0].length);
  }
  return kinds;
}
