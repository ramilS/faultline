const BROWSERS: ReadonlyArray<readonly [RegExp, string]> = [
  [/\bEdg(e|A|iOS)?\//, "Edge"],
  [/\b(OPR|Opera)\//, "Opera"],
  [/\b(Firefox|FxiOS)\//, "Firefox"],
  [/\b(Chrome|CriOS|Chromium)\//, "Chrome"],
  [/\bVersion\/[\d.]+.*\bSafari\//, "Safari"]
];

const SYSTEMS: ReadonlyArray<readonly [RegExp, string]> = [
  [/\b(iPhone|iPad|iPod)\b/, "iOS"],
  [/\bAndroid\b/, "Android"],
  [/\bWindows\b/, "Windows"],
  [/\bCrOS\b/, "ChromeOS"],
  [/\bMac OS X\b|\bMacintosh\b/, "macOS"],
  [/\bLinux\b/, "Linux"]
];

function firstMatch(userAgent: string, patterns: ReadonlyArray<readonly [RegExp, string]>): string | null {
  return patterns.find(([pattern]) => pattern.test(userAgent))?.[1] ?? null;
}

export function describeUserAgent(userAgent: string): string {
  const trimmed = userAgent.trim();
  if (trimmed === "") {
    return "Unknown device";
  }
  const browser = firstMatch(trimmed, BROWSERS);
  const system = firstMatch(trimmed, SYSTEMS);
  if (browser !== null && system !== null) {
    return `${browser} on ${system}`;
  }
  return browser ?? system ?? trimmed;
}
