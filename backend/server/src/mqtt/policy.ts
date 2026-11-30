// Topic rules from protocol/mqtt.md. Shared by every broker implementation so
// the embedded broker and Mosquitto enforce the same access model.

export const TOPIC_ROOT = "kiosk";

/** Topics a device publishes (device -> server). */
export const DEVICE_PUBLISH = ["status", "heartbeat", "events"] as const;
/** Topics a device subscribes to (server -> device). */
export const DEVICE_SUBSCRIBE = ["commands", "image/available", "metadata"] as const;

export type DeviceTopic = (typeof DEVICE_PUBLISH)[number];
export type ServerTopic = (typeof DEVICE_SUBSCRIBE)[number];

/** Largest payload accepted from a device. Events cap messages at 500 chars; this leaves room. */
export const MAX_DEVICE_PAYLOAD_BYTES = 16 * 1024;

const UUID_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/;

export const isDeviceUuid = (s: string | undefined): s is string => !!s && UUID_RE.test(s);

export const deviceTopic = (uuid: string, sub: DeviceTopic | ServerTopic) => `${TOPIC_ROOT}/${uuid}/${sub}`;

/** Exact-match check: no wildcards, own prefix only. */
export function canDevicePublish(uuid: string, topic: string): boolean {
  return DEVICE_PUBLISH.some((t) => topic === deviceTopic(uuid, t));
}

export function canDeviceSubscribe(uuid: string, topic: string): boolean {
  return DEVICE_SUBSCRIBE.some((t) => topic === deviceTopic(uuid, t));
}

/** Splits kiosk/{uuid}/{sub} for device-originated topics. Null for anything else. */
export function parseDeviceTopic(topic: string): { uuid: string; sub: DeviceTopic } | null {
  const m = /^kiosk\/([^/]+)\/(status|heartbeat|events)$/.exec(topic);
  if (!m || !isDeviceUuid(m[1])) return null;
  return { uuid: m[1], sub: m[2] as DeviceTopic };
}
