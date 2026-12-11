import { ApiError } from "../api/client";
import {
  isErrorActionId,
  type ErrorActionId,
  type ErrorCode,
} from "../types/api";

export interface ViewErrorState {
  code: ErrorCode;
  message: string;
  maxSupportedN?: string;
  suggestedActions?: ErrorActionId[];
}

export function toViewError(
  err: unknown,
  fallbackCode: ErrorCode = "ERR_RUNTIME_IO",
  fallbackMessage?: string,
): ViewErrorState {
  if (err instanceof ApiError) {
    const validActions = err.suggestedActions?.filter((a): a is ErrorActionId =>
      isErrorActionId(a),
    );
    const result: ViewErrorState = {
      code: err.code,
      message: err.message,
    };
    if (err.maxSupportedN !== undefined) {
      result.maxSupportedN = err.maxSupportedN;
    }
    if (validActions && validActions.length > 0) {
      result.suggestedActions = validActions;
    }
    return result;
  }

  if (err instanceof Error && err.message.trim().length > 0) {
    return {
      code: fallbackCode,
      message: fallbackMessage
        ? `${fallbackMessage} : ${err.message}`
        : err.message,
    };
  }

  return {
    code: fallbackCode,
    message: fallbackMessage ?? "Erreur interne inattendue.",
  };
}
