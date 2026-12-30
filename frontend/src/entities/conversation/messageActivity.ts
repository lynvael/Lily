import type {
  MessageActivity,
  MessageActivityEntry,
  MessageActivityRound,
} from "../../shared/api/backend";

export function emptyActivityIndex(version = 1): MessageActivity {
  return { version, entries: [], rounds: [] };
}

function validEntryId(entry: MessageActivityEntry | null | undefined): string {
  return entry !== null && typeof entry === "object" && typeof entry.id === "string"
    ? entry.id
    : "";
}

export function upsertActivityEntries(
  current: readonly MessageActivityEntry[],
  incoming: readonly MessageActivityEntry[],
): MessageActivityEntry[] {
  if (incoming.length === 0) {
    return current as MessageActivityEntry[];
  }
  const entries = [...current];
  const positions = new Map<string, number>();
  for (let index = 0; index < entries.length; index += 1) {
    positions.set(entries[index].id, index);
  }
  for (const entry of incoming) {
    const id = validEntryId(entry);
    if (id === "") {
      continue;
    }
    const existing = positions.get(id);
    if (existing === undefined) {
      positions.set(id, entries.length);
      entries.push(entry);
    } else {
      entries[existing] = entry;
    }
  }
  return entries;
}

export function upsertActivityRounds(
  current: readonly MessageActivityRound[],
  incoming: readonly MessageActivityRound[],
): MessageActivityRound[] {
  if (incoming.length === 0) {
    return current as MessageActivityRound[];
  }
  const rounds = [...current];
  const positions = new Map<number, number>();
  for (let index = 0; index < rounds.length; index += 1) {
    positions.set(rounds[index].number, index);
  }
  for (const round of incoming) {
    if (
      round === null ||
      typeof round !== "object" ||
      !Number.isInteger(round.number) ||
      round.number < 1
    ) {
      continue;
    }
    const existing = positions.get(round.number);
    if (existing === undefined) {
      positions.set(round.number, rounds.length);
      rounds.push(round);
    } else {
      rounds[existing] = round;
    }
  }
  rounds.sort((left, right) => left.number - right.number);
  return rounds;
}

export function applyActivityUpdate(
  activity: MessageActivity | undefined,
  entries: readonly MessageActivityEntry[] | undefined,
  rounds: readonly MessageActivityRound[] | undefined,
  fallbackVersion = 1,
): MessageActivity {
  const previous = activity ?? emptyActivityIndex(fallbackVersion);
  return {
    version: previous.version,
    entries: upsertActivityEntries(previous.entries, entries ?? []),
    rounds: upsertActivityRounds(previous.rounds, rounds ?? []),
  };
}

/**
 * Merges a stored snapshot index with the live event index. Entry order
 * follows the snapshot (or the live index when no snapshot exists); live-only
 * entries are appended. Conflicting entries prefer the live copy only when it
 * was touched after the snapshot fetch began.
 */
export function mergeActivityIndex(
  snapshot: MessageActivity | undefined,
  live: MessageActivity | undefined,
  preferLive: boolean,
): MessageActivity | undefined {
  if (snapshot === undefined) {
    return live;
  }
  if (live === undefined) {
    return snapshot;
  }
  let changed = false;
  const entries = [...snapshot.entries];
  const entryPositions = new Map<string, number>();
  for (let index = 0; index < entries.length; index += 1) {
    entryPositions.set(entries[index].id, index);
  }
  for (const entry of live.entries) {
    const position = entryPositions.get(entry.id);
    if (position === undefined) {
      entryPositions.set(entry.id, entries.length);
      entries.push(entry);
      changed = true;
    } else if (preferLive && entries[position] !== entry) {
      entries[position] = entry;
      changed = true;
    }
  }

  const rounds = [...snapshot.rounds];
  const roundPositions = new Map<number, number>();
  for (let index = 0; index < rounds.length; index += 1) {
    roundPositions.set(rounds[index].number, index);
  }
  for (const round of live.rounds) {
    const position = roundPositions.get(round.number);
    if (position === undefined) {
      roundPositions.set(round.number, rounds.length);
      rounds.push(round);
      changed = true;
    } else if (preferLive && rounds[position] !== round) {
      rounds[position] = round;
      changed = true;
    }
  }
  if (rounds.some((round, index) => index > 0 && round.number < rounds[index - 1].number)) {
    rounds.sort((left, right) => left.number - right.number);
  }
  const version = preferLive ? live.version : snapshot.version;
  if (version !== snapshot.version) {
    changed = true;
  }
  if (!changed) {
    return snapshot;
  }
  return { version, entries, rounds };
}
