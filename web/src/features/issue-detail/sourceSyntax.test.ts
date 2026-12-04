import assert from "node:assert/strict";
import { test } from "node:test";

import { sourceLanguage, tokenizeSourceLines, type SourceToken } from "./sourceSyntax.ts";

function kindsOf(line: readonly SourceToken[]): string[] {
  return line.filter((token) => token.text.trim() !== "").map((token) => `${token.kind}:${token.text}`);
}

test("sourceLanguage: JavaScript-family files, however the extension is cased", () => {
  for (const name of ["app.js", "lib/index.mjs", "a.cjs", "view.jsx"]) {
    assert.equal(sourceLanguage(name), "javascript", name);
  }
  for (const name of ["src/App.TSX", "x.ts", "lib/index.mts", "a.cts"]) {
    assert.equal(sourceLanguage(name), "typescript", name);
  }
});

test("sourceLanguage: ignores a query string or fragment on a bundled asset URL", () => {
  assert.equal(sourceLanguage("https://cdn.example.com/app.js?v=3"), "javascript");
  assert.equal(sourceLanguage("https://cdn.example.com/app.js#L4"), "javascript");
});

test("sourceLanguage: recognises the languages other SDKs send source context for", () => {
  const expected = {
    "Exporter.java": "java",
    "com/shop/Main.kt": "kotlin",
    "View.swift": "swift",
    "/app/shop/cart.py": "python",
    "handler.go": "go",
    "app/models/order.rb": "ruby",
    "src/Cart.php": "php",
    "Orders.cs": "csharp",
    "src/main.rs": "rust",
    "crash.c": "c",
    "engine.cpp": "cpp",
    "include/engine.h": "cpp",
    "include/engine.hpp": "cpp"
  };
  for (const [name, language] of Object.entries(expected)) {
    assert.equal(sourceLanguage(name), language, name);
  }
});

test("sourceLanguage: is null for a language the highlighter does not know", () => {
  for (const name of ["lib/main.dart", "", "Makefile", "app.js.map", "notes.txt"]) {
    assert.equal(sourceLanguage(name), null, name);
  }
});

test("tokenizeSourceLines: returns one list of tokens per input line", () => {
  const lines = ["const a = 1;", "", "return a;"];

  assert.equal(tokenizeSourceLines(lines, "javascript").length, lines.length);
});

test("tokenizeSourceLines: rejoining a line's tokens gives back exactly the source text", () => {
  const lines = ["  const total = await charge({ id: order.id })", "\tif (a < b && c > d) {", "  // note: <b>bold</b>"];

  const tokenised = tokenizeSourceLines(lines, "javascript");

  tokenised.forEach((line, index) => {
    assert.equal(line.map((token) => token.text).join(""), lines[index]);
  });
});

test("tokenizeSourceLines: tells keywords, strings and comments apart", () => {
  const [line] = tokenizeSourceLines(['return "done"; // finished'], "javascript");

  const kinds = kindsOf(line);
  assert.ok(kinds.includes("keyword:return"), kinds.join(" | "));
  assert.ok(kinds.some((kind) => kind.startsWith("string:")), kinds.join(" | "));
  assert.ok(kinds.includes("comment:// finished"), kinds.join(" | "));
});

test("tokenizeSourceLines: a block comment that spans lines is a comment on every line it covers", () => {
  const [first, second, third] = tokenizeSourceLines(["/* starts here", "   still inside", "   ends */ run()"], "javascript");

  assert.ok(kindsOf(first).every((kind) => kind.startsWith("comment:")), kindsOf(first).join(" | "));
  assert.ok(kindsOf(second).every((kind) => kind.startsWith("comment:")), kindsOf(second).join(" | "));
  assert.ok(kindsOf(third)[0].startsWith("comment:"), kindsOf(third).join(" | "));
});

test("tokenizeSourceLines: colours a Kotlin line by Kotlin's keywords", () => {
  const [line] = tokenizeSourceLines(['val total = charge("order") // retried'], "kotlin");

  const kinds = kindsOf(line);
  assert.ok(kinds.includes("keyword:val"), kinds.join(" | "));
  assert.ok(kinds.includes('string:"order"'), kinds.join(" | "));
  assert.ok(kinds.includes("comment:// retried"), kinds.join(" | "));
});

test("tokenizeSourceLines: reads a hash as a Python comment, which JavaScript's rules would not", () => {
  const [line] = tokenizeSourceLines(["total = 0  # reset"], "python");

  assert.ok(kindsOf(line).includes("comment:# reset"), kindsOf(line).join(" | "));
});

test("tokenizeSourceLines: markup in source stays text, never something a renderer could interpret", () => {
  const hostile = '<img src=x onerror="alert(1)">';

  const [line] = tokenizeSourceLines([`const x = "${hostile}";`], "javascript");

  assert.equal(line.map((token) => token.text).join(""), `const x = "${hostile}";`);
  assert.ok(line.every((token) => typeof token.text === "string"));
});

test("tokenizeSourceLines: no lines, no tokens", () => {
  assert.deepEqual(tokenizeSourceLines([], "javascript"), []);
});
