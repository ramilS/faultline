import type { NotificationHeaderInput } from "../../api.ts";

/** A header row. A stored row left with a blank value keeps the value on the server. */
export interface HeaderRow {
  name: string;
  value: string;
  stored: boolean;
}

export function headerRowsError(rows: readonly HeaderRow[]): string | null {
  for (const row of rows) {
    const name = row.name.trim();
    if (name === "" && row.value.trim() !== "") {
      return "Name every header that has a value.";
    }
    if (name !== "" && !row.stored && row.value.trim() === "") {
      return `Enter a value for ${name}.`;
    }
  }
  return null;
}

/** A stored header left blank goes as null, which keeps its value on the server. */
export function toHeaderInputs(rows: readonly HeaderRow[]): NotificationHeaderInput[] {
  return rows
    .filter((row) => row.name.trim() !== "")
    .map((row) => {
      const value = row.value.trim();
      return { name: row.name.trim(), value: row.stored && value === "" ? null : value };
    });
}
