# Settings contract (development)

The controller firmware is authoritative for parameter keys, grouping, types,
labels, units and current values. The dashboard fetches one document only when
the operator opens the settings dialog using the gear in the selected device's
instrument card. The global overview has no settings action. The dashboard never
uses another device's document.

GET /api/v1/devices/{id}/settings returns a versioned document:

- schema_version: 1
- device_id: the requested controller ID
- firmware_version: the firmware version
- revision: non-negative revision of the settings snapshot
- groups: ordered array of {title, fields}; each field has key, label, type, value,
  and optionally unit. Supported scalar types are boolean, integer, number,
  text, enum (string). A null value means unavailable.

The server supplies this document via SettingsProvider. No firmware transport is
connected yet, so the endpoint returns 503 settings_unavailable for known
controllers. Unknown controllers return 404. The simulator does not invent
parameters. The browser validates the shape and renders strings as text.

The present dialog is read-only. Future write operations need a firmware-declared
editable schema including range/step or enum choices, confirmation of applied
revision, permissions, and authoritative mode/motor interlocks at the firmware.
The server must never implicitly apply a setting based on a client-supplied label
or silently apply a schema belonging to a different firmware version.

## Согласование на этапе стенда (2026-12-30)

Не фиксировать окончательный набор групп/параметров до получения ESP32-S3
и согласования структуры прошивки. В будущем блоки интерфейса можно
организовать по стабильным договорённым группам, а значения, пределы и
возможность изменения получать от контроллера. Предпочтение — чтение при
открытии диалога, а не постоянная отправка всех настроек с телеметрией.
Существующий браузер уже делает отдельный GET только при открытии;
получение актуальных значений от физического устройства, write/ACK,
конкретные группы и редактирование остаются будущим этапом. Настройки
SQLite-журналов — отдельная серверная функция.
