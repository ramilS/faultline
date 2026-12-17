import {
  siAndroid,
  siApple,
  siBrave,
  siBun,
  siDart,
  siDebian,
  siDeno,
  siDiscord,
  siDjango,
  siDotnet,
  siElectron,
  siFastapi,
  siFedora,
  siFirefox,
  siFlask,
  siFlutter,
  siGithub,
  siGitlab,
  siGo,
  siGoogle,
  siGooglechat,
  siGooglechrome,
  siHuawei,
  siIos,
  siJavascript,
  siJira,
  siKotlin,
  siKtor,
  siLaravel,
  siLinear,
  siLinux,
  siMacos,
  siNestjs,
  siNodedotjs,
  siNtfy,
  siOpenjdk,
  siOpera,
  siPhp,
  siPython,
  siReact,
  siRuby,
  siRubyonrails,
  siRust,
  siSafari,
  siSamsung,
  siScala,
  siSpring,
  siSymfony,
  siTelegram,
  siUbuntu,
  siVivaldi,
  siXiaomi,
  siZulip,
  type SimpleIcon
} from "simple-icons";

export type BrandCategory = "os" | "browser" | "device" | "runtime" | "platform" | "tracker" | "channel";

type ReportedCategory = "os" | "browser" | "device" | "runtime";
type BrandRule = readonly [pattern: RegExp, icon: SimpleIcon];

const REPORTED_NAMES: Record<ReportedCategory, readonly BrandRule[]> = {
  os: [
    [/^(ios|ipados|iphone os)(?![a-z])/, siIos],
    [/^(mac ?os( ?x)?|os x)(?![a-z])/, siMacos],
    [/^(watchos|tvos|visionos)(?![a-z])/, siApple],
    [/^android(?![a-z])/, siAndroid],
    [/^ubuntu(?![a-z])/, siUbuntu],
    [/^debian(?![a-z])/, siDebian],
    [/^fedora(?![a-z])/, siFedora],
    [/^(gnu\/)?linux(?![a-z])/, siLinux]
  ],
  browser: [
    [/^(google |headless ?)?chrome(?! ?os(?![a-z]))(?![a-z])/, siGooglechrome],
    [/^firefox(?![a-z])/, siFirefox],
    [/^(mobile )?safari(?![a-z])/, siSafari],
    [/^opera(?![a-z])/, siOpera],
    [/^brave(?![a-z])/, siBrave],
    [/^vivaldi(?![a-z])/, siVivaldi]
  ],
  device: [
    [/^(apple|iphone|ipad|ipod|imac|imacpro|mac|macbook|macbookair|macbookpro|macmini|macpro|appletv)(?![a-z])/, siApple],
    [/^watch\d+,\d+$/, siApple],
    [/^(samsung(?![a-z])|sm-[a-z]\d)/, siSamsung],
    [/^(google|pixel)(?![a-z])/, siGoogle],
    [/^(xiaomi|redmi)(?![a-z])/, siXiaomi],
    [/^huawei(?![a-z])/, siHuawei]
  ],
  runtime: [
    [/^node(js)?(?![a-z])/, siNodedotjs],
    [/^deno(?![a-z])/, siDeno],
    [/^bun(?![a-z])/, siBun],
    [/^electron(?![a-z])/, siElectron],
    [/^c?python(?![a-z])/, siPython],
    [/^openjdk(?![a-z])/, siOpenjdk],
    [/^\.net(?![a-z])/, siDotnet],
    [/^go(?![a-z])/, siGo],
    [/^ruby(?![a-z])/, siRuby],
    [/^php(?![a-z])/, siPhp],
    [/^rustc?(?![a-z])/, siRust],
    [/^dart(?![a-z])/, siDart],
    [/^flutter(?![a-z])/, siFlutter]
  ]
};

const IDENTIFIERS: Record<Exclude<BrandCategory, ReportedCategory>, ReadonlyMap<string, SimpleIcon>> = {
  platform: new Map([
    ["javascript", siJavascript],
    ["javascript-browser", siJavascript],
    ["node", siNodedotjs],
    ["nestjs", siNestjs],
    ["react-native", siReact],
    ["python", siPython],
    ["python-django", siDjango],
    ["python-fastapi", siFastapi],
    ["python-flask", siFlask],
    ["go", siGo],
    ["ruby", siRuby],
    ["ruby-rails", siRubyonrails],
    ["php", siPhp],
    ["php-laravel", siLaravel],
    ["php-symfony", siSymfony],
    ["rust", siRust],
    ["jvm-spring", siSpring],
    ["jvm-ktor", siKtor],
    ["kotlin-multiplatform", siKotlin],
    ["scala", siScala],
    ["dotnet", siDotnet],
    ["android", siAndroid],
    ["ios", siIos]
  ]),
  tracker: new Map([
    ["linear", siLinear],
    ["github", siGithub],
    ["gitlab", siGitlab],
    ["jira", siJira]
  ]),
  channel: new Map([
    ["telegram", siTelegram],
    ["discord", siDiscord],
    ["googlechat", siGooglechat],
    ["ntfy", siNtfy],
    ["zulip", siZulip]
  ])
};

export function brandIconFor(category: BrandCategory, value: string): SimpleIcon | null {
  switch (category) {
    case "platform":
    case "tracker":
    case "channel":
      return IDENTIFIERS[category].get(value) ?? null;
    default: {
      const name = value.trim().toLowerCase();
      return REPORTED_NAMES[category].find(([pattern]) => pattern.test(name))?.[1] ?? null;
    }
  }
}
