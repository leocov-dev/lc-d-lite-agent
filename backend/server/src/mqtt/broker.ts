import type { DeviceTopic, ServerTopic } from "./policy.js";

/** What a broker calls back into. Implemented by MqttService. */
export interface BrokerHooks {
  /** MQTT username = device UUID, password = device token. True only for a known, unrevoked token owned by that UUID. */
  verifyDevice(uuid: string, token: string): Promise<boolean>;
  /** A device published to one of its own topics. Payload is not validated yet. */
  onDeviceMessage(uuid: string, sub: DeviceTopic, payload: Buffer): Promise<void>;
  /** Broker-observed connection state. Implementations that cannot observe it rely on status/last will instead. */
  onConnection(uuid: string, connected: boolean): Promise<void>;
}

export interface PublishOptions {
  qos: 0 | 1;
  retain: boolean;
}

/**
 * One broker abstraction for the embedded Aedes broker and (later) Mosquitto
 * with the dynamic security plugin. Same auth model and topics either way.
 */
export interface DeviceBroker {
  readonly kind: string;
  start(hooks: BrokerHooks): Promise<void>;
  close(): Promise<void>;
  /** Publishes server -> device on kiosk/{uuid}/{sub}. */
  publish(uuid: string, sub: ServerTopic, payload: object, opts: PublishOptions): Promise<void>;
  /** Drops the device's live session. Its token is already rejected by verifyDevice. */
  revokeDevice(uuid: string): Promise<void>;
  /** Removes the retained message on kiosk/{uuid}/{sub}. */
  clearRetained(uuid: string, sub: ServerTopic): Promise<void>;
  /** Whether the device has a live session, or undefined if this broker cannot tell. */
  isConnected(uuid: string): boolean | undefined;
  /** True when the broker restarts with the server, so no device session survives a restart. */
  readonly ephemeral: boolean;
}

export const DEVICE_BROKER = Symbol("DEVICE_BROKER");
