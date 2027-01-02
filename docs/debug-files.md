# Readable stack traces

## Source maps

`sentry-cli` and the `@sentry/*` bundler plugins upload source maps directly,
authenticated with a per-project [artifact token](#android-readable-stack-traces).
Polundra's own upload endpoint works alongside them. Commit association (`setCommits`)
is accepted and discarded: Polundra tracks no repositories.

## Android: readable stack traces

R8 and ProGuard rename classes and methods, so an Android crash arrives as
`a.b.c`. Upload the build's `mapping.txt` and Polundra retraces the frames each
time an issue is opened. Events are stored as the SDK sent them, and grouping and
fingerprints still see the obfuscated names.

Uploads authenticate with a per-project **artifact token**. An owner creates one
on the project's *Debug files* screen, and the raw token is shown once, at
creation; the list afterwards shows only a prefix. The same is available over the
API with `POST /api/v1/projects/<slug>/artifact-tokens` and a JSON body of
`{"name": "gradle"}`, whose reply carries the `raw_token`.

With the Sentry Android Gradle plugin, point it at Polundra. `org` must be set
but Polundra ignores its value, and `projectName` is the project slug:

```kotlin
sentry {
    url = "https://polundra.example.com"
    org = "polundra"
    projectName = "web"
    // export SENTRY_AUTH_TOKEN=<raw_token>
}
```

The plugin uploads the mapping by default. Or upload one by hand:

```sh
SENTRY_AUTH_TOKEN=<raw_token> sentry-cli --url https://polundra.example.com \
  upload-proguard --org polundra --project web path/to/mapping.txt
```

Both `sentry-cli` 2.x (one multipart request) and 3.x (chunked) work; the protocols
were recorded from 2.58.6 and 3.8.0. The Gradle plugin runs whichever `sentry-cli`
it bundles, which was not tested. A frame is retraced only when its event names the
mapping in `debug_meta` (`{"type": "proguard", "uuid": …}`), which the SDK does from
the `sentry-debug-meta.properties` the plugin or `upload-proguard --write-properties`
generates. Source file names come from the SDK, or are guessed as `<Class>.java`, so
a Kotlin frame can show a `.java` name.

A mapping is capped at 200MB uncompressed and, once uploaded, is immutable: a
second upload naming the same mapping UUID with different content is rejected.

Every release build uploads a mapping under a new UUID, local builds included,
so each project keeps only its 30 most recently used mappings, and separately
its 30 most recently used native debug files; older ones are deleted as new
ones arrive. A crash retraced or symbolicated with a file counts as a use, as
does re-uploading it, so the build your users run outlives a run of local
builds. Set `POLUNDRA_DEBUG_FILE_RETENTION` to change the count, or to `0` to
keep everything.

Each project may store 1 GiB of source maps, mappings, and native debug files
combined, counted as stored (gzip-compressed) bytes; an upload that would
exceed it is refused with `413`. Re-uploading content the project already holds
always succeeds. Set `POLUNDRA_ARTIFACT_QUOTA_BYTES` to change the cap, or to
`0` to remove it.

The *Debug files* screen lists what a project stores and the releases each file
belongs to. A source map has the release its upload named, if any. Uploads of
mappings and native debug files name no release, so Polundra takes it from the
crashes: it appears once a crash of that release was retraced or symbolicated with the file,
and a file no crash has used yet shows none. Each file keeps its 20 most recently
used releases, and a release name over 200 bytes is not recorded. An owner can delete a file there, or
with `DELETE /api/v1/projects/<slug>/artifacts/<type>/<id>`, where the type
(`source_map`, `proguard_mapping` or `native_debug_file`) and the id come from
`GET /api/v1/projects/<slug>/artifacts`. Stack traces that used the file lose what
it resolved, and its UUID can then be uploaded again, with different content too.

## Apple native symbols

Polundra accepts the Mach-O files inside Apple dSYM bundles through the
current chunked debug-file protocol. Create an artifact token for the target
project, then run:

```sh
SENTRY_AUTH_TOKEN=<raw_token> sentry-cli --url https://polundra.example.com \
  debug-files upload --org polundra --project web path/to/App.app.dSYM
```

Thin and universal Mach-O files are supported. Each architecture is indexed by
its embedded `LC_UUID`; filenames are never trusted as debug identifiers, and a
universal file is stored and charged only once. When an event's
`debug_meta.images` names that UUID, Polundra translates `instruction_addr`
from the reported image load address and resolves the best available function,
source file, and line from DWARF while leaving the stored event unchanged.

Uploads are project-scoped and immutable by UUID. Re-uploading identical
content is a no-op; different content under an occupied UUID is rejected.
Retention and the quota apply as for [ProGuard mappings](#android-readable-stack-traces).
Polundra does not provide stack walking, source bundles, BCSymbolMap handling,
Apple system symbols, or the legacy `upload-dsym` endpoint.
