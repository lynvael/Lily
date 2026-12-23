/** Текст ошибки из неизвестного исключения (bound-методы отклоняют RuntimeError). */
export function errorMessage(error: unknown): string {
  if (error instanceof Error && error.message) {
    return error.message;
  }
  if (typeof error === "string" && error) {
    return error;
  }
  return "Неизвестная ошибка";
}
