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
  private readonly buffer: Array<T | undefined>;
  private head = 0;
  private count = 0;
  private _droppedCount = 0;
  private _version = 0;
  private paused = false;
  private frozenSnapshot: readonly T[] | null = null;

  constructor(capacity = 10_000) {
    if (!Number.isInteger(capacity) || capacity <= 0) {
      throw new RangeError("LogRingBuffer capacity must be a positive integer");
    }
    this._capacity = capacity;
    this.buffer = new Array<T | undefined>(capacity);
  }

  get capacity(): number {
    return this._capacity;
  }

  get size(): number {
    return this.count;
  }

  get droppedCount(): number {
    return this._droppedCount;
  }

  get version(): number {
    return this._version;
  }

  isPaused(): boolean {
    return this.paused;
  }

  push(item: T): void {
    if (this.count < this._capacity) {
      const writeIdx = (this.head + this.count) % this._capacity;
      this.buffer[writeIdx] = item;
      this.count += 1;
    } else {
      this.buffer[this.head] = item;
      this.head = (this.head + 1) % this._capacity;
      this._droppedCount += 1;
    }
    this._version += 1;
  }

  pushMany(batch: readonly T[]): void {
    for (let i = 0; i < batch.length; i += 1) {
      const item = batch[i];
      if (item !== undefined) {
        this.push(item);
      }
    }
  }

  getAt(index: number): T | undefined {
    if (!Number.isInteger(index) || index < 0 || index >= this.count) {
      return undefined;
    }
    return this.buffer[(this.head + index) % this._capacity];
  }

  private toArray(): T[] {
    const out = new Array<T>(this.count);
    for (let i = 0; i < this.count; i += 1) {
      out[i] = this.buffer[(this.head + i) % this._capacity] as T;
    }
    return out;
  }

  setPaused(paused: boolean): void {
    if (paused === this.paused) {
      return;
    }
    this.paused = paused;
    if (paused) {
      this.frozenSnapshot = this.toArray();
    } else {
      this.frozenSnapshot = null;
    }
  }

  getVisible(): readonly T[] {
    if (this.paused && this.frozenSnapshot !== null) {
      return this.frozenSnapshot;
    }
    return this.toArray();
  }

  getAll(): readonly T[] {
    return this.toArray();
  }

  clear(): void {
    this.buffer.fill(undefined);
    this.head = 0;
    this.count = 0;
    this._droppedCount = 0;
    this._version += 1;
    if (this.paused) {
      this.frozenSnapshot = [];
    }
  }
}
