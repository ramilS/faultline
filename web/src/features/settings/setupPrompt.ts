export const SETUP_PLATFORMS = [
  { value: "javascript-browser", label: "JavaScript (browser)" },
  { value: "node", label: "Node.js" },
  { value: "react-native", label: "React Native" },
  { value: "android", label: "Android" },
  { value: "ios", label: "iOS" },
  { value: "python", label: "Python" },
  { value: "go", label: "Go" },
  { value: "java", label: "Java / Kotlin" },
  { value: "dotnet", label: ".NET" },
  { value: "php", label: "PHP" }
] as const;

export type SetupPlatform = (typeof SETUP_PLATFORMS)[number]["value"];

export interface SetupPromptInput {
  platform: SetupPlatform;
  origin: string;
  slug: string;
  dsn: string | null;
}

interface PlatformGuide {
  sdk: string;
  init: string;
  uploads: string | null;
  verify: string;
}

const ORG = "faultline";

export function setupPlatformFor(projectPlatform: string | undefined): SetupPlatform {
  if (projectPlatform === undefined) {
    return "javascript-browser";
  }
  if (projectPlatform === "nestjs") {
    return "node";
  }
  if (projectPlatform === "android" || projectPlatform === "ios" || projectPlatform === "go") {
    return projectPlatform;
  }
  if (projectPlatform.startsWith("python")) {
    return "python";
  }
  if (projectPlatform.startsWith("php")) {
    return "php";
  }
  if (projectPlatform.startsWith("jvm") || projectPlatform === "scala" || projectPlatform === "kotlin-multiplatform") {
    return "java";
  }
  return "javascript-browser";
}

export function buildSetupPrompt({ platform, origin, slug, dsn }: SetupPromptInput): string {
  const label = SETUP_PLATFORMS.find((option) => option.value === platform)?.label ?? platform;
  const guide = guideFor(platform, origin, slug);
  const steps = [
    `Install the SDK. ${guide.sdk} Take the current version from the official Sentry docs or the package registry, and confirm the package name there before installing.`,
    `Initialize it as early as possible at startup. ${guide.init} Read the DSN from configuration (for example a SENTRY_DSN environment variable). Set the release to the version this build produces (app version or git commit SHA) and the environment to the deployment environment.`,
    ...(guide.uploads === null ? [] : [guide.uploads]),
    `Verify. ${guide.verify} Then open ${origin}/${slug}/issues and confirm the test error arrived with a readable stack trace. Remove the test code afterwards.`
  ];

  return [
    `Set up error monitoring in this repository with Faultline, a self-hosted error tracker that speaks the Sentry protocol. Use the official Sentry SDK and tooling; only the DSN and the upload URL point at Faultline instead of sentry.io.`,
    "",
    `Stack: ${label}. If the repository uses a different stack or framework, tell me before continuing.`,
    "",
    "Faultline project:",
    `- URL: ${origin}`,
    `- DSN: ${dsn ?? "ask me for it: it is on the project's SDK setup & keys screen"}`,
    `- Project slug: ${slug} (use it wherever Sentry tooling asks for a project)`,
    `- Organization: "${ORG}" (required by Sentry tooling, ignored by Faultline)`,
    "",
    "Steps:",
    ...steps.map((step, index) => `${index + 1}. ${step}`),
    "",
    "Rules:",
    "- Do not run `sentry-cli login` or the Sentry wizard: they sign in to sentry.io, not to Faultline.",
    "- The artifact token is a secret: read it from the SENTRY_AUTH_TOKEN environment variable, never commit it or write it into a config file. The DSN is not a secret.",
    "- Faultline is tested with sentry-cli 2.x and 3.x.",
    "- Faultline does not accept source bundles (source context upload), .NET or Linux debug files, or the legacy `upload-dsym` endpoint. Leave those features off. Commit association is accepted and ignored.",
    "- Show me every change to CI configuration and every new secret it needs before you finish."
  ].join("\n");
}

function artifactToken(origin: string, slug: string): string {
  return `Ask me to create an artifact token at ${origin}/${slug}/settings/debug-files (an owner can; the token is shown once) and to export it as SENTRY_AUTH_TOKEN locally and in CI.`;
}

function cliEnvironment(origin: string, slug: string): string {
  return `SENTRY_URL=${origin} SENTRY_ORG=${ORG} SENTRY_PROJECT=${slug}`;
}

function guideFor(platform: SetupPlatform, origin: string, slug: string): PlatformGuide {
  const token = artifactToken(origin, slug);
  switch (platform) {
    case "javascript-browser":
      return {
        sdk: "Use `@sentry/browser`, or the framework SDK when the app uses one (`@sentry/react`, `@sentry/vue`, `@sentry/angular`, `@sentry/sveltekit`, `@sentry/nextjs`).",
        init: "Call `Sentry.init({ dsn, release, environment })` in the entry module, before the app renders.",
        uploads: `Upload source maps for every production build. ${token} Use the Sentry bundler plugin for the project's bundler (Vite, webpack, Rollup or esbuild; current releases publish it as \`@sentry/bundler-plugins\`, older ones as \`@sentry/vite-plugin\` and similar, so follow the current docs) with \`url: "${origin}"\`, \`org: "${ORG}"\`, \`project: "${slug}"\`, \`authToken: process.env.SENTRY_AUTH_TOKEN\` and the same release name as the SDK. Enable source map generation for production builds and delete the .map files after upload so they are not served. Without a plugin, run \`sentry-cli sourcemaps inject <dist>\` and then \`sentry-cli sourcemaps upload --release <release> <dist>\` with ${cliEnvironment(origin, slug)} set.`,
        verify: 'Add a temporary button or startup line that runs `setTimeout(() => { throw new Error("Faultline test error"); })`, build for production, serve the build and trigger it.'
      };
    case "node":
      return {
        sdk: "Use `@sentry/node`, or `@sentry/nestjs` for NestJS.",
        init: "Put `Sentry.init({ dsn, release, environment })` in an `instrument` module and load it before anything else (`node --import ./instrument.mjs` for ESM, or the first `require` for CommonJS).",
        uploads: `If the code is compiled or bundled (TypeScript, esbuild, webpack), upload source maps of the build output. ${token} After the build, run \`sentry-cli sourcemaps inject <dist>\` and \`sentry-cli sourcemaps upload --release <release> <dist>\` with ${cliEnvironment(origin, slug)} set, using the SDK's release name. Skip this step for plain JavaScript run as written.`,
        verify: 'Add a temporary script or route that calls `Sentry.captureException(new Error("Faultline test error"))` and then `await Sentry.flush(2000)`, and run it.'
      };
    case "react-native":
      return {
        sdk: "Use `@sentry/react-native`; for Expo also add the `@sentry/react-native/expo` config plugin and wrap the Metro config with `@sentry/react-native/metro`.",
        init: "Call `Sentry.init({ dsn, environment })` in the app entry and wrap the root component with `Sentry.wrap`. The SDK derives the release from the native app version.",
        uploads: `Upload JavaScript source maps, the Android ProGuard/R8 mapping and iOS dSYMs on release builds. ${token} The SDK's Gradle and Xcode build steps run sentry-cli: create \`android/sentry.properties\` and \`ios/sentry.properties\` with \`defaults.url=${origin}\`, \`defaults.org=${ORG}\` and \`defaults.project=${slug}\`, and leave \`auth.token\` out so SENTRY_AUTH_TOKEN from the environment is used. For Expo, configure the same URL, organization and project in the config plugin as the current docs describe. Turn off source context and Android native symbol uploads.`,
        verify: 'Add a temporary button that runs `throw new Error("Faultline test error")`, make a release build on a device or simulator without the debugger attached, and press it.'
      };
    case "android":
      return {
        sdk: "Apply the Sentry Android Gradle plugin (`io.sentry.android.gradle`) to the app module; it adds the `io.sentry:sentry-android` SDK itself.",
        init: 'Declare the DSN as `<meta-data android:name="io.sentry.dsn" android:value="..." />` in AndroidManifest.xml (or initialize the SDK manually if the app already does). The SDK sets the release from the application id and version.',
        uploads: `Upload the ProGuard/R8 mapping of every minified build. ${token} Configure the plugin with \`sentry { url = "${origin}"; org = "${ORG}"; projectName = "${slug}"; authToken = System.getenv("SENTRY_AUTH_TOKEN"); autoUploadProguardMapping = true }\`, and set \`includeSourceContext\` and \`uploadNativeSymbols\` to false.`,
        verify: 'Add a temporary button that throws `RuntimeException("Faultline test error")`, install a minified release build, and press it; the stack trace must show your original class names.'
      };
    case "ios":
      return {
        sdk: "Add the Sentry SDK with Swift Package Manager from `https://github.com/getsentry/sentry-cocoa.git` (CocoaPods is no longer a supported installation method).",
        init: "Call `SentrySDK.start { options in options.dsn = ... }` in the app's init or `application(_:didFinishLaunchingWithOptions:)`. The SDK sets the release from the bundle version.",
        uploads: `Upload dSYMs for every release build. ${token} Set Debug Information Format to "DWARF with dSYM File" for Release, then add a Run Script build phase that runs \`sentry-cli debug-files upload "$DWARF_DSYM_FOLDER_PATH"\` with ${cliEnvironment(origin, slug)} exported and SENTRY_AUTH_TOKEN from the environment; follow the current Sentry docs for the phase's input files and \`ENABLE_USER_SCRIPT_SANDBOXING\`. Do not pass \`--include-sources\`.`,
        verify: 'Add a temporary button that calls `SentrySDK.capture(error: NSError(domain: "FaultlineTest", code: 1))` and another that crashes with `fatalError("Faultline test crash")`; run a release build without the debugger attached, press them, and relaunch the app so the crash report is sent.'
      };
    case "python":
      return {
        sdk: "Use `sentry-sdk`; its Django, Flask and FastAPI integrations turn on by themselves when the framework is installed.",
        init: "Call `sentry_sdk.init(dsn=..., release=..., environment=...)` before the app or framework is created.",
        uploads: null,
        verify: "Add a temporary route or management command that runs `raise RuntimeError(\"Faultline test error\")`, and call it."
      };
    case "go":
      return {
        sdk: "Use `github.com/getsentry/sentry-go`, plus its middleware for the HTTP framework in use (net/http, Gin, Echo, Fiber and others ship as sub-packages).",
        init: "Call `sentry.Init(sentry.ClientOptions{Dsn: ..., Release: ..., Environment: ...})` at the start of `main`, and `defer sentry.Flush(2 * time.Second)`.",
        uploads: null,
        verify: 'Add a temporary command or handler that calls `sentry.CaptureException(errors.New("Faultline test error"))` and flushes, and run it.'
      };
    case "java":
      return {
        sdk: "Use `io.sentry:sentry`; for Spring Boot use the Sentry Spring Boot starter that matches the Spring Boot major version, and add the Logback or Log4j2 integration if the app logs errors through them.",
        init: "With Spring Boot set `sentry.dsn`, `sentry.release` and `sentry.environment` in application properties; otherwise call `Sentry.init { options -> ... }` at startup. Add the application's own package to in-app includes so its frames are marked as in-app.",
        uploads: `Uploads are needed only for obfuscated builds: then upload the ProGuard mapping with \`sentry-cli upload-proguard\` (${cliEnvironment(origin, slug)}). ${token} If the Sentry Gradle or Maven plugin is used, turn off its source context upload.`,
        verify: 'Add a temporary endpoint or startup line that calls `Sentry.captureException(RuntimeException("Faultline test error"))`, and run it.'
      };
    case "dotnet":
      return {
        sdk: "Use the `Sentry` NuGet package, or `Sentry.AspNetCore` for ASP.NET Core.",
        init: "For ASP.NET Core call `builder.WebHost.UseSentry(o => { o.Dsn = ...; o.Release = ...; o.Environment = ...; })`; otherwise wrap startup in `SentrySdk.Init(...)`. Ship portable PDBs (or embed them) so stack traces carry file names and line numbers.",
        uploads: "Leave the MSBuild properties `SentryUploadSymbols` and `SentryUploadSources` off: Faultline accepts no .NET debug files.",
        verify: 'Add a temporary endpoint or startup line that calls `SentrySdk.CaptureException(new Exception("Faultline test error"))`, and run it.'
      };
    case "php":
      return {
        sdk: "Use `sentry/sentry`, or `sentry/sentry-laravel` for Laravel and `sentry/sentry-symfony` for Symfony.",
        init: "Call `\\Sentry\\init(['dsn' => ..., 'release' => ..., 'environment' => ...])` at bootstrap, or set the DSN, release and environment in the framework integration's configuration.",
        uploads: null,
        verify: 'Add a temporary route or console command that runs `throw new \\RuntimeException("Faultline test error");`, and call it.'
      };
  }
}
