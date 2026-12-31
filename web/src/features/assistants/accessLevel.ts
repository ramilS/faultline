import type { AccessLevel } from "@/api";

export const ACCESS_LABELS: Record<AccessLevel, string> = {
  read: "Read only",
  read_write: "Read and write",
  admin: "Admin"
};

export function grantableAccess(isOwner: boolean): AccessLevel[] {
  return isOwner ? ["read", "read_write", "admin"] : ["read", "read_write"];
}

export function grantedAccess(scope: string): AccessLevel {
  const scopes = scope.split(" ");
  if (scopes.includes("mcp:admin")) {
    return "admin";
  }
  return scopes.includes("mcp:write") ? "read_write" : "read";
}
