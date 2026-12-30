export function ProfilesEmptyHint({
  loading,
  onOpenProfiles,
}: {
  loading: boolean;
  onOpenProfiles: () => void;
}) {
  if (loading) {
    return <p className="text-xs text-muted-foreground">Loading profiles…</p>;
  }
  return (
    <p className="text-xs text-muted-foreground">
      No profiles configured —{" "}
      <button
        type="button"
        onClick={onOpenProfiles}
        className="font-medium text-foreground underline underline-offset-2 hover:text-primary"
      >
        open Engine profiles
      </button>
    </p>
  );
}
