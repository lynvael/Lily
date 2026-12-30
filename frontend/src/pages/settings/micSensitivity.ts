import {
  MAX_MIC_SENSITIVITY_DB,
  MIN_MIC_SENSITIVITY_DB,
} from "../../shared/api/defaults.ts";

const DBFS_SPAN = MAX_MIC_SENSITIVITY_DB - MIN_MIC_SENSITIVITY_DB;

export function dbfsToPercent(db: number): number {
  const clamped = Math.min(
    MAX_MIC_SENSITIVITY_DB,
    Math.max(MIN_MIC_SENSITIVITY_DB, db),
  );
  return ((clamped - MIN_MIC_SENSITIVITY_DB) / DBFS_SPAN) * 100;
}

export function formatDbfs(db: number | null): string {
  return db === null ? "—" : `${Math.round(db)} dBFS`;
}
