export type ApiErrorKind = 'http' | 'network' | 'timeout' | 'aborted' | 'bad_response';

export interface ApiErrorInit {
  kind: ApiErrorKind;
  status?: number;
  code?: string;
  message?: string;
  retryAfter?: number | null;
}

const DEFAULT_CODES: Record<Exclude<ApiErrorKind, 'http'>, string> = {
  network: 'network_error',
  timeout: 'timeout',
  aborted: 'aborted',
  bad_response: 'bad_response',
};

/** The only error type the API layer throws. */
export class ApiError extends Error {
  readonly kind: ApiErrorKind;
  /** HTTP status, or 0 when there was no HTTP response. */
  readonly status: number;
  /** Server error code, or http_<status>, network_error, timeout, aborted, bad_response. */
  readonly code: string;
  /** Seconds from the Retry-After header, when the server sent one. */
  readonly retryAfter: number | null;

  constructor(init: ApiErrorInit) {
    const status = init.status ?? 0;
    const code = init.code ?? (init.kind === 'http' ? `http_${status}` : DEFAULT_CODES[init.kind]);
    super(init.message ?? code);
    Object.setPrototypeOf(this, ApiError.prototype);
    this.name = 'ApiError';
    this.kind = init.kind;
    this.status = status;
    this.code = code;
    this.retryAfter = init.retryAfter ?? null;
  }
}

export function isApiError(e: unknown): e is ApiError {
  return e instanceof ApiError;
}
