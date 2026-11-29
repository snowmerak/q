let sequence = 0;

export function createRequestId(): string {
  const timestamp = Date.now().toString(36);
  const counter = (++sequence).toString(36);
  const random1 = Math.random().toString(36).slice(2);
  const random2 = Math.random().toString(36).slice(2);
  return `req-${timestamp}-${counter}-${random1 + random2 || "0"}`;
}
