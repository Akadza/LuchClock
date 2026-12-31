# ESP-IDF — базовая версия для ESP32-S3 N16R8

31.12.2026. SDK проверен компиляцией для ESP32-S3 в GitHub Actions.
Физическая ревизия N16R8, flash, PSRAM и линии платы ещё не проверены.
Версия старого ESP8266 не меняется.

[Сборки стенда](https://github.com/Akadza/LuchClock/actions/runs/52942925783)
на ревизии 8c07a0b с подключённым сетевым клиентом прошли для Virtual,
AS5600 и ACE. ESP-IDF сообщил total image size 812236 / 965404 / 836552
байта соответственно. Для AS5600 фактическая длина неподписанного
app.bin — 0xebb90, свободно 85% слота. DIRAM по карте компоновки —
112462 байта. Это статический размер, динамическое потребление при
Wi-Fi/TLS и размеры стеков нужно измерить на железе.

Текущая конфигурация из sdkconfig.defaults — 16 МиБ DIO 40 МГц, частота
ЦП 240 МГц, системный тик 1 мс, PSRAM отключена. Это стартовый стендовый
профиль до идентификации модуля. Источник зависимостей —
[espressif/cjson 1.7.19~2](https://components.espressif.com/components/espressif/cjson/versions/1.7.19~2),
хеш и версия закреплены в dependencies.lock из сборки IDF.
[Образ NVS](https://docs.espressif.com/projects/esp-idf/en/v6.1.1/esp32s3/api-reference/storage/nvs_partition_gen.html)
готовится штатным генератором, отдельно от прошивки.

## 1. Выбор

**ESP-IDF v6.1.1**, target `esp32s3`: официальный подписанный bugfix
release от 16 ноября 2026, commit начинается с `051e4c4`.
На 31 декабря официальный releases/latest указывает на этот тег.
Предыдущее решение v5.5.7 пересмотрено до создания первого CMake-проекта:
у нас нет существующей IDF-прошивки, которую придётся мигрировать.
Серия 6.1 выпущена в августе 2026 и находится в Service (12 месяцев);
срок поддержки 30 месяцев с первого стабильного тега, ориентир февраль 2029.
Серия 5.5 уже в Maintenance. Сам Espressif рекомендует новую стабильную
версию для нового проекта. Не брать moving branch, master, beta либо
автоматически обновлять SDK на действующем устройстве.

| Альтернатива | Решение |
|---|---|
| 5.5.7 | Контрольный резерв, только если воспроизведём блокирующий дефект 6.1.1. Не поддерживать две production сборки без необходимости. |
| 6.0.x | Более старая серия; нет причины выбирать её вместо подтверждённого 6.1.1. |
| 6.1.0 | Выбираем последующий bugfix 6.1.1, а не первый релиз серии. |
| 6.2 / pre-release / master | Roadmap/ветка не равны опубликованному стабильному тегу. |

Релиз 6.1.1 включает исправления supplicant security и HTTP server
Content-Length; HTTPS OTA теперь отклоняет обычный HTTP, если явно не
разрешён. Контроллерный вход сервера использует HTTPS, закрытый CA и Bearer
для конкретного clock-N. Взаимная TLS-аутентификация не применяется.
Панель на HTTP — отдельный интерфейс. Клиент OTA ещё предстоит реализовать. Не включать HTTP OTA в прошивке. Другие изменения
из release notes (P4 XIP/cache, BLE audio) не считаем исправлениями именно S3.
Полный changelog через отдельный интерактивный release-notes портал не
удалось получить в текстовом виде; проверены доступные официальные release
notes, migration guides, аппаратные errata и отдельные issues, а не все дефекты SDK.

Особенности новой major-версии:
- Новый I2C master driver и явные зависимости компонентов; не переносить
  Arduino Wire и старые драйверы. Конечные тайм-ауты и независимая защита.
- Встроенный компонент json удалён в 6.0: при выборе cJSON использовать
  managed `espressif/cjson`, lockfile и ограниченные размеры пакетов.
- Picolibc — default libc с 6.0; проверять printf/format/time и совместимость
  библиотек. Не переносить бинарные зависимости ESP8266/Newlib.
- Проверить конкретные API и Kconfig при первом build; не копировать
  старый sdkconfig. В частности native rollback, signed apps, PSRAM, watchdog.
  Не отключать проверку сертификатов, подписи или rollback ради компиляции.

Источники: [v6.1.1](https://github.com/espressif/esp-idf/releases/tag/v6.1.1),
[latest release](https://github.com/espressif/esp-idf/releases/latest),
[v6.1](https://github.com/espressif/esp-idf/releases/tag/v6.1),
[политика поддержки](https://docs.espressif.com/projects/esp-idf/en/v6.1.1/esp32s3/versions.html),
[миграция 6.0](https://docs.espressif.com/projects/esp-idf/en/v6.1.1/esp32s3/migration-guides/release-6.x/6.0/index.html),
[миграция 6.1](https://docs.espressif.com/projects/esp-idf/en/v6.1.1/esp32s3/migration-guides/release-6.x/6.1/index.html).
Переоценивать выбор при выявлении блокирующей ошибки.

## 2. Модуль и настройки памяти

Официальный ESP32-S3-DevKitC-1-N16R8: ESP32-S3-WROOM-1,
16 MiB Quad SPI Flash + 8 MiB Octal PSRAM; два LX7, до 240 MHz,
512 KiB внутренней SRAM всего (не столько свободного heap). Проверить маркировку,
реальную ревизию, chip_info/esptool, flash ID/size, PSRAM init/size и jumper/power
схему при получении; магазинное название не является доказательством.
Модуль WROOM-2, N8R8 или клон требуют повторной проверки.
**Температурный предел именно N16R8: –40…+65 °C ambient** по datasheet
v1.8; включение PSRAM ECC позволяет до +85 °C с ценой 1/16 PSRAM
(8 MiB × 15/16 = 7.5 MiB до служебных расходов). Это пределы модуля,
не гарантия температурного диапазона всей DevKit/корпуса. Для башни
зафиксировать максимальную температуру внутри шкафа, оценить ECC по
стендовому тесту; до измерения не обещать +85 °C. По той же таблице
типовая Flash до 80 MHz, без auto-suspend.

Начальная конфигурация (проектные defaults при создании CMake, не прошитая BOM):
- 16 MiB Flash, Quad, консервативный режим DIO и 40 MHz для bring-up;
  80 MHz Flash — после теста; точную поддерживаемую комбинацию F4R8 сверить
  с detected flash и таблицей SDK. Octal PSRAM 80 MHz **только** при подтверждении
  модуля; без экспериментальных 120 MHz, XIP и stack в PSRAM. Если проверенный
  режим нестабилен — сначала диагностика реального питания/платы, не mask error.
- 240 MHz исходный верхний CPU budget, без DFS/auto-light-sleep, BLE и
  Wi-Fi modem sleep на первом стенде (постоянное питание); измерить IDF tick,
  загрузку, jitter, температуру и потребление, потом оптимизировать.
- Строго зарезервировать GPIO26–32 под память, на N16R8 также GPIO35–37
  (дополнительные линии Octal). GPIO0/3/45/46 — strapping; 19/20 — native USB;
  43/44 — UART0 на официальном DevKit; RGB LED GPIO38 на v1.1, GPIO48 на v1.0.
  Не выбирать окончательную схему SDA/SCL, приводов или напряжения до
  фактической ревизии. 3.3 V логика, проверка pull-up модуля AS5600, отдельный
  безопасный контур питания/пускателя.

Ссылки: [WROOM-1 Datasheet v1.8](https://documentation.espressif.com/esp32-s3-wroom-1_wroom-1u_datasheet_en.pdf),
[DevKitC-1 v1.1](https://docs.espressif.com/projects/esp-dev-kits/en/latest/esp32s3/esp32-s3-devkitc-1/user_guide_v1.1.html),
[MSPI, v6.1.1](https://docs.espressif.com/projects/esp-idf/en/v6.1.1/esp32s3/api-guides/flash_psram_config.html),
[external RAM, v6.1.1](https://docs.espressif.com/projects/esp-idf/en/v6.1.1/esp32s3/api-guides/external-ram.html).

## 3. Риски, errata и входные критерии

Не переносить errata/хаки ESP8266. Таблица включает аппаратные ограничения
и отдельно сообщения о программных дефектах. Не выдавать issue другого
рабочего сценария за воспроизведённую ошибку нашего SDK/платы.

| Риск | Решение и проверка |
|---|---|
| CACHE-126 (S3 rev 0.0/0.1/0.2) | Ошибка cache writeback; workaround встроен в 5.2+. Не обходить SDK cache/flash APIs. Многозадачный тест с NVS/OTA, случайные чтения RAM. |
| RTC-126, ANALOG-160 | RTC read после light sleep и недопустимая комбинация analog sleep (последняя обходится SDK). Не использовать sleep/ULP/touch на первом профиле. |
| USBOTG-4289 | Некоторые ранние партии не поддерживают USB-OTG download; это не то же, что native USB Serial/JTAG. Проверить обе recovery paths, не менять eFuse. |
| RMT-176 | Idle level continuous TX имеет erratum, work-around в IDF >=5.0. Не использовать RMT для реле/контактора; стартовый/аварийный OFF проверять физически. |
| ADC-183, LCD-239, TOUCH-100 | Не используем LCD/touch/ADC2 DMA; при расширении аппаратуры пересмотреть. |
| MSPI 120 MHz | Документация предупреждает о температурной нестабильности высокочастотных режимов. Для башни особенно нежелательно; длительный прогон при диапазоне температуры эксплуатации. |
| PSRAM/cache-off и DMA | При обычных flash erase/write внешняя RAM недоступна с выключенным cache. Критичные данные, stack, DMA descriptors в internal RAM; не предполагать стабильной latency внешней памяти; OTA только при безопасном остановленном приводе. |
| I2C | Новый master driver, 100 kHz baseline, конечный timeout, единственный owner. Issue [#19173](https://github.com/espressif/esp-idf/issues/19173) открыт: на S3 при USB/DMA camera нагрузке вызов мог не вернуться до WDT; Espressif разъясняет software timeout. Не доказано для AS5600/6.1.1. Отдельная задача управления должна контролировать возраст последнего валидного sample, а аппаратный fail-safe — отключение при недоступном CPU. Не отключать watchdog. Проверить отрыв/восстановление I2C, SDA stuck, NVS writes. Async master экспериментальный; не нужен. |
| USB Serial/JTAG | При полном буфере без терминала логирование может задержаться до 50 ms; native USB исчезает при deep sleep или переназначении GPIO. USB-лог не в control path, UART fallback. |
| Wi-Fi / BIP | В старой серии 5.5.7 исправлен порядок IPN защищённых broadcast management frames; старые ESP AP/STA могут быть несовместимы после 256 кадров на IGTK. Все 4 платы с новой версией; тест на реальном роутере/AP с его PMF, переподключение при reboot, не отключать PMF ради теста. |
| TCP/TLS | Блокирующий esp_http_client в сетевой задаче, один persistent handle для обычного exchange, читать ответ полностью, закрывать/переустанавливать при ошибке; отдельный handle OTA. Проверить CA PEM, IP SAN, UTC/notBefore и 9999 expiry, timeouts, повтор hello/event ACK, отсутствие heap leak на тысячах reconnect. |
| OTA | Известный исторический [#13065](https://github.com/espressif/esp-idf/issues/13065) partial download; закрыт, не считаем воспроизведённым дефектом 6.1.1. Начать с обычного streaming GET, SHA-256, native signature validation и rollback; Range/resume отключены на ESP до испытаний, сервер продолжает поддерживать Range. |

Источники: [ESP32-S3 SoC Errata v1.3](https://documentation.espressif.com/esp-chip-errata/en/latest/esp32s3/esp-chip-errata-en-master-esp32s3.pdf),
[совместимость ревизий](https://github.com/espressif/esp-idf/blob/master/COMPATIBILITY.md),
[USB Serial/JTAG 6.1.1](https://docs.espressif.com/projects/esp-idf/en/v6.1.1/esp32s3/api-guides/usb-serial-jtag-console.html),
[I2C 6.1.1](https://docs.espressif.com/projects/esp-idf/en/v6.1.1/esp32s3/api-reference/peripherals/i2c.html),
[HTTP client 6.1.1](https://docs.espressif.com/projects/esp-idf/en/v6.1.1/esp32s3/api-reference/protocols/esp_http_client.html),
[HTTPS OTA 6.1.1](https://docs.espressif.com/projects/esp-idf/en/v6.1.1/esp32s3/api-reference/system/esp_https_ota.html),
[OTA state/rollback](https://docs.espressif.com/projects/esp-idf/en/v6.1.1/esp32s3/api-reference/system/ota.html).

## 4. Воспроизводимость

Не устанавливать SDK на towerclock: он нужен на PC/CI для сборки.
На рабочем ПК установить через официальный EIM `eim install -i v6.1.1`
или `git clone -b v6.1.1 --recursive https://github.com/espressif/esp-idf.git esp-idf-v6.1.1`,
затем штатный installer ESP-IDF для OS/target. При первом build зафиксировать
полный SHA `git rev-parse HEAD`, submodules, `idf.py --version`, версии toolchain
из установленного IDF, Python requirements, sdkconfig.defaults, partition CSV,
dependencies.lock если используются managed components, ELF/map, app.bin и SHA.
Никаких локальных патчей SDK без отдельного воспроизводимого теста.
Не коммитить enrollment, Wi-Fi secrets, NVS dump, приватные signing keys
или build/; signing выполняется доверенным инструментом отдельно от Git.

При смене SDK повторить сборку, size, host simulation, UART/native USB,
WDT/brownout, I2C, Wi-Fi+NTP+TLS, подписанный образ/откат и сравнить
internal heap, largest block, stack HWM, worst-case latency и GPIO timing.
Отдельно проверять совместимость старого bootloader с новым приложением:
OTA не меняет bootloader/partition layout. Сохранять ELF для символизации panic.
