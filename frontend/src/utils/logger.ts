export type LogLevel = 'debug' | 'info' | 'warn' | 'error';

export interface LogEvent {
  level: LogLevel;
  namespace: string;
  message: string;
  request_id?: string;
  fields?: Record<string, unknown>;
}

const levelPriority: Record<LogLevel, number> = {
  debug: 10,
  info: 20,
  warn: 30,
  error: 40,
};

const sensitiveKeyFragments = [
  'api_key',
  'apikey',
  'authorization',
  'auth_token',
  'content',
  'cookie',
  'password',
  'secret',
  'token',
];

let activeLevel: LogLevel = readStoredLogLevel();

function readStoredLogLevel(): LogLevel {
  if (typeof localStorage === 'undefined') {
    return 'info';
  }
  const value = localStorage.getItem('mrrss_log_level') as LogLevel | null;
  return value && value in levelPriority ? value : 'info';
}

export function setLogLevel(level: string | undefined) {
  if (level && level in levelPriority) {
    activeLevel = level as LogLevel;
    if (typeof localStorage !== 'undefined') {
      localStorage.setItem('mrrss_log_level', activeLevel);
    }
  }
}

export function createRequestId(): string {
  if (typeof crypto !== 'undefined' && 'randomUUID' in crypto) {
    return `web-${crypto.randomUUID()}`;
  }
  return `web-${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`;
}

export function redactFields(fields: Record<string, unknown> = {}): Record<string, unknown> {
  const result: Record<string, unknown> = {};
  for (const [key, value] of Object.entries(fields)) {
    if (isSensitiveKey(key)) {
      result[key] = '[REDACTED]';
    } else if (typeof value === 'string' && value.length > 500) {
      result[key] = `${value.slice(0, 500)}...[truncated]`;
    } else if (Array.isArray(value)) {
      result[key] = value.slice(0, 50);
    } else {
      result[key] = value;
    }
  }
  return result;
}

function isSensitiveKey(key: string): boolean {
  const lower = key.toLowerCase();
  return sensitiveKeyFragments.some((fragment) => lower.includes(fragment));
}

function shouldLog(level: LogLevel): boolean {
  return levelPriority[level] >= levelPriority[activeLevel];
}

function writeConsole(event: LogEvent) {
  const fields = event.fields ? redactFields(event.fields) : undefined;
  const args = fields ? [event.message, fields] : [event.message];
  switch (event.level) {
    case 'debug':
      console.debug(`[${event.namespace}]`, ...args);
      break;
    case 'warn':
      console.warn(`[${event.namespace}]`, ...args);
      break;
    case 'error':
      console.error(`[${event.namespace}]`, ...args);
      break;
    default:
      console.log(`[${event.namespace}]`, ...args);
      break;
  }
}

function sendToBackend(event: LogEvent) {
  const requestID = event.request_id || createRequestId();
  void fetch('/api/logs/frontend', {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      'X-Request-ID': requestID,
    },
    body: JSON.stringify({
      level: event.level,
      namespace: event.namespace,
      message: event.message,
      request_id: requestID,
      fields: redactFields(event.fields),
      time: new Date().toISOString(),
    }),
  }).catch((error) => {
    console.debug('[frontend-logger] failed to send log event', error);
  });
}

export function createLogger(namespace: string) {
  function log(level: LogLevel, message: string, fields: Record<string, unknown> = {}, requestID?: string) {
    if (!shouldLog(level)) return;
    const event = { level, namespace, message, fields, request_id: requestID };
    writeConsole(event);
    sendToBackend(event);
  }

  return {
    debug: (message: string, fields?: Record<string, unknown>, requestID?: string) =>
      log('debug', message, fields, requestID),
    info: (message: string, fields?: Record<string, unknown>, requestID?: string) =>
      log('info', message, fields, requestID),
    warn: (message: string, fields?: Record<string, unknown>, requestID?: string) =>
      log('warn', message, fields, requestID),
    error: (message: string, fields?: Record<string, unknown>, requestID?: string) =>
      log('error', message, fields, requestID),
  };
}

export async function fetchWithRequestId(input: string | URL | Request, init: RequestInit = {}, requestID = createRequestId()) {
  const headers = new Headers(init.headers);
  headers.set('X-Request-ID', requestID);
  const response = await fetch(input, { ...init, headers });
  return { response, requestID };
}
