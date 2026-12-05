import { linkify } from "@/lib/linkify";

/** Renders text with its http(s) URLs as links that open in a new tab. */
export function LinkifiedText({ text }: { text: string }) {
  return linkify(text).map((segment, index) =>
    segment.kind === "link" ? (
      <a
        key={index}
        href={segment.href}
        target="_blank"
        rel="noopener noreferrer"
        className="text-primary break-all underline underline-offset-2 hover:no-underline"
      >
        {segment.text}
      </a>
    ) : (
      segment.text
    )
  );
}
