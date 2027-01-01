"use strict";

/* eslint-env node */

// Run with: node --test agent/internal/web/tests/*.test.js
const assert = require("node:assert");
const fs = require("node:fs");
const path = require("node:path");
const test = require("node:test");
const vm = require("node:vm");

// The scripts of the page are no modules, so they are run like the page does.
const page = vm.createContext({});
vm.runInContext(fs.readFileSync(path.join(__dirname, "../static/loglook.js"), "utf8"), page);

const samples = JSON.parse(fs.readFileSync(path.join(__dirname, "../../../../testdata/log-lines.json"), "utf8"));

for (const { line, parts } of samples) {
  test(`taken apart: ${line || "an empty line"}`, () => {
    const kinds = Array.from(page.logKinds(line));
    const found = [];
    kinds.forEach((kind, i) => {
      if (!kind) return;
      if (i > 0 && kinds[i - 1] === kind) found[found.length - 1] += line[i];
      else found.push(`${kind} ${line[i]}`);
    });
    assert.deepStrictEqual(found, parts);
  });
}
