import { ErrorNotice } from "../../../shared/ui/ErrorNotice";
import { useChatStore } from "../../../entities/conversation";

export function ErrorBanner() {
  const error = useChatStore((state) => state.error);
  const dismissError = useChatStore((state) => state.dismissError);
  const historyFetching = useChatStore((state) => state.historyFetching);
  const retryLoadHistory = useChatStore((state) => state.retryLoadHistory);

  if (!error) {
    return null;
  }

  const retry =
    error.operation === "history.load"
      ? {
          onRetry: () => void retryLoadHistory(),
          retrying: historyFetching,
        }
      : undefined;

  return (
    <ErrorNotice
      operation={error.operation}
      diagnostic={error.diagnostic}
      onRetry={retry?.onRetry}
      retrying={retry?.retrying}
      onDismiss={dismissError}
      className="mx-6 mt-3"
    />
  );
}
