import { encode } from "uqr";

interface QrCodeProps {
  value: string;
  label: string;
}

const MODULE_PIXELS = 4;

export function qrModulePath(data: readonly (readonly boolean[])[]): string {
  const segments: string[] = [];
  data.forEach((row, y) => {
    row.forEach((dark, x) => {
      if (dark) {
        segments.push(`M${x} ${y}h1v1h-1z`);
      }
    });
  });
  return segments.join("");
}

export function QrCode({ value, label }: QrCodeProps) {
  const { data, size } = encode(value, { ecc: "M", border: 2 });
  return (
    <svg
      role="img"
      aria-label={label}
      viewBox={`0 0 ${size} ${size}`}
      width={size * MODULE_PIXELS}
      height={size * MODULE_PIXELS}
      shapeRendering="crispEdges"
      className="rounded-md"
    >
      <rect width={size} height={size} fill="#ffffff" />
      <path d={qrModulePath(data)} fill="#000000" />
    </svg>
  );
}
