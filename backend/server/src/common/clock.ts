/** Injectable time source so tests can move time (e.g. pairing-code expiry). */
export class Clock {
  private offsetMs = 0;
  now(): Date {
    return new Date(Date.now() + this.offsetMs);
  }
  nowIso(): string {
    return this.now().toISOString();
  }
  /** Tests only. */
  advance(ms: number): void {
    this.offsetMs += ms;
  }
}
