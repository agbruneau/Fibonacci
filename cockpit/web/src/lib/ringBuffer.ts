export interface LogEntry {
  id: number;
  target_id?: string;
  stream?: "stderr" | "stdout";
  line: string;
  level?: string;
  timestamp?: string;
}

export class LogRingBuffer<T = LogEntry> {
  private readonly _capacity: number;
  private items: T[] = [];
  private _droppedCount = 0;
  private paused = false;
  private frozenSnapshot: readonly T[] | null = null;

  constructor(capacity = 10_000) {
    if (!Number.isInteger(capacity) || capacity <= 0) {
      throw new RangeError("LogRingBuffer capacity must be a positive integer");
    }
    this._capacity = capacity;
  }

  get capacity(): number {
    return this._capacity;
  }

  get size(): number {
    return this.items.length;
  }

  get droppedCount(): number {
    return this._droppedCount;
  }

  isPaused(): boolean {
    return this.paused;
  }

  push(item: T): void {
    if (this.items.length >= this._capacity) {
      this.items.shift();
      this._droppedCount += 1;
    }
    this.items.push(item);
  }

  pushMany(batch: readonly T[]): void {
    for (const item of batch) {
      this.push(item);
    }
  }

  setPaused(paused: boolean): void {
    if (paused === this.paused) {
      return;
    }
    this.paused = paused;
    if (paused) {
      this.frozenSnapshot = [...this.items];
    } else {
      this.frozenSnapshot = null;
    }
  }

  getVisible(): readonly T[] {
    if (this.paused && this.frozenSnapshot !== null) {
      return this.frozenSnapshot;
    }
    return [...this.items];
  }

  getAll(): readonly T[] {
    return [...this.items];
  }

  clear(): void {
    this.items = [];
    this._droppedCount = 0;
    if (this.paused) {
      this.frozenSnapshot = [];
    }
  }
}
