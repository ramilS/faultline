import assert from "node:assert/strict";
import { test } from "node:test";

import { linkify } from "./linkify.ts";

test("links an http and an https URL inside text", () => {
  assert.deepEqual(linkify("GET https://api.example.com/v1/users?id=7 failed, see http://status.example.com"), [
    { kind: "text", text: "GET " },
    { kind: "link", text: "https://api.example.com/v1/users?id=7", href: "https://api.example.com/v1/users?id=7" },
    { kind: "text", text: " failed, see " },
    { kind: "link", text: "http://status.example.com", href: "http://status.example.com/" }
  ]);
});

test("leaves sentence punctuation and an unopened bracket outside the link", () => {
  assert.deepEqual(linkify("(see https://example.com/a.)"), [
    { kind: "text", text: "(see " },
    { kind: "link", text: "https://example.com/a", href: "https://example.com/a" },
    { kind: "text", text: ".)" }
  ]);
});

test("keeps a bracket the URL opened itself", () => {
  const [, link] = linkify("at https://en.wikipedia.org/wiki/Faults_(geology) now");
  assert.deepEqual(link, {
    kind: "link",
    text: "https://en.wikipedia.org/wiki/Faults_(geology)",
    href: "https://en.wikipedia.org/wiki/Faults_(geology)"
  });
});

test("does not link schemes other than http and https", () => {
  for (const text of ["javascript:alert(1)", "data:text/html,<b>x</b>", "file:///etc/passwd", "ftp://example.com"]) {
    assert.deepEqual(linkify(text), [{ kind: "text", text }], text);
  }
});

test("stops a URL at markup characters, which stay plain text", () => {
  assert.deepEqual(linkify('<a href="https://evil.example/x">click</a>'), [
    { kind: "text", text: '<a href="' },
    { kind: "link", text: "https://evil.example/x", href: "https://evil.example/x" },
    { kind: "text", text: '">click</a>' }
  ]);
});

test("returns text without URLs as one segment, and nothing for empty text", () => {
  assert.deepEqual(linkify("TypeError: x is undefined"), [{ kind: "text", text: "TypeError: x is undefined" }]);
  assert.deepEqual(linkify(""), []);
});

test("keeps a bare scheme with no host as text", () => {
  assert.deepEqual(linkify("https:// is broken"), [{ kind: "text", text: "https:// is broken" }]);
});
