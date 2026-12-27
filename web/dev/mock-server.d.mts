export function start(options?: { port?: number; demo?: boolean; stepMs?: number }): Promise<{ url: string; close(): Promise<unknown> }>;
