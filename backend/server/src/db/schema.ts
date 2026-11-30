// Portable across SQLite and PostgreSQL: TEXT and INTEGER only.
// Timestamps are ISO-8601 UTC strings with milliseconds (sortable as text).
// JSON is stored as TEXT.

export interface GroupsTable {
  id: string;
  name: string;
  created_at: string;
}

export interface PairingCodesTable {
  id: string;
  code_hash: string;
  group_id: string;
  created_at: string;
  expires_at: string;
  used_at: string | null;
  used_by_device_uuid: string | null;
}

export interface DevicesTable {
  uuid: string;
  group_id: string;
  name: string;
  hardware_model: string;
  software_version: string;
  capabilities_json: string;
  token_hash: string;
  token_issued_at: string;
  revoked_at: string | null;
  config_version: number;
  heartbeat_interval_s: number;
  timezone: string | null;
  rotation: number;
  registered_at: string;
  last_seen_at: string | null;
  last_heartbeat_json: string | null;
  online: number;
  status_changed_at: string | null;
  config_updated_at: string | null;
}

export interface DeviceEventsTable {
  event_id: string;
  device_uuid: string;
  type: string;
  severity: string;
  occurred_at: string;
  received_at: string;
  message: string | null;
  data_json: string;
}

export interface Database {
  groups: GroupsTable;
  pairing_codes: PairingCodesTable;
  devices: DevicesTable;
  device_events: DeviceEventsTable;
}
