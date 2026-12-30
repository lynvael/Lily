import { getBackend, type JournalBounds } from "../shared/api/backend";
import { readJournalBounds } from "../entities/journal";

/** Opens the Journal window at the remembered bounds (or the backend default). */
export function openJournalWindow(bounds?: JournalBounds): Promise<void> {
  const target = bounds ?? readJournalBounds();
  return getBackend().openJournal(target);
}
