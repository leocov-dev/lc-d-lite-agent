import { ArgumentsHost, Catch, HttpException, Logger, type ExceptionFilter } from "@nestjs/common";
import type { Response } from "express";

/** Error codes from protocol/schemas/rest/error.schema.json. */
export type ErrorCode =
  | "validation_failed"
  | "unauthorized"
  | "device_revoked"
  | "pairing_code_invalid"
  | "pairing_code_expired"
  | "pairing_code_used"
  | "rate_limited"
  | "not_found"
  | "server_error";

export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: ErrorCode,
    message: string,
    readonly retryAfterS?: number,
  ) {
    super(message);
  }
}

function codeForStatus(status: number): ErrorCode {
  if (status === 401) return "unauthorized";
  if (status === 404) return "not_found";
  if (status === 429) return "rate_limited";
  if (status >= 400 && status < 500) return "validation_failed";
  return "server_error";
}

/** Every error leaves the API in the protocol error shape. Never echoes request bodies. */
@Catch()
export class ApiErrorFilter implements ExceptionFilter {
  private readonly log = new Logger("ApiError");

  catch(err: unknown, host: ArgumentsHost): void {
    const res = host.switchToHttp().getResponse<Response>();
    let status = 500;
    let body: { code: ErrorCode; message: string; retry_after_s?: number };

    if (err instanceof ApiError) {
      status = err.status;
      body = { code: err.code, message: err.message };
      if (err.retryAfterS) {
        body.retry_after_s = err.retryAfterS;
        res.setHeader("Retry-After", String(err.retryAfterS));
      }
    } else if (err instanceof HttpException) {
      status = err.getStatus();
      const code = codeForStatus(status);
      body = { code, message: status === 404 ? "Not found" : code === "validation_failed" ? "Invalid request" : "Request failed" };
    } else {
      // Log type and message only; messages from our code never contain secrets.
      this.log.error(err instanceof Error ? `${err.name}: ${err.message}` : "unknown error");
      body = { code: "server_error", message: "Internal error" };
    }
    res.status(status).json({ error: body });
  }
}
