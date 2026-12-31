# ESP-IDF — базовая версия для ESP32-S3 N16R8

Дата решения: 2026-12-31. Статус: **выбран SDK для разработки**, реальная плата,
toolchain и сборка ещё не проверены. Относится только к новой прошивке, не ESP8266.

## 1. Выбор

**ESP-IDF v5.5.7**, target `esp32s3`, официальный подписанный release tag
(в release notes commit начинается с `90072eb`; релиз опубликован 16 декабря).
Не брать moving branch, master, beta или случайный архив. Это patch-релиз
зрелой серии 5.5, с исправлениями, а не утверждение отсутствия дефектов.
Официальная поддержка серии — 30 месяцев с первого стабильного 5.5
(июль 2025; ориентир окончания январь 2028). С июля 2026 серия в maintenance:
только существенные исправления и безопасность. Контроль EOL и advisories
при каждой стабильной сборке, отдельная проверка миграции на поддерживаемую
ветку заранее (ориентир не позднее осени 2027). Не обновлять SDK автоматически
на работающих часах. Сохранять последний проверенный build и работать с
смешанными версиями протокола при последовательном OTA.

| Альтернатива | Почему не сейчас |
|---|---|
| 5.4 и старше | Меньше остающийся срок поддержки; нет причины начинать новый проект на старом baseline. |
| 6.0.x | Разумный следующий кандидат, более длительная поддержка. Переход на major означает заново проверять драйверы, toolchain, конфигурацию и поведение OTA; преимуществ для нашего небольшого контроллера пока не измерено. |
| 6.1.x | Более свежая функциональная серия с меньшей историей эксплуатации. Новые функции не требуются. Может стать кандидатом при пересмотре. |
| 6.2 / pre-release / master | Roadmap не является выпущенным тегом. Не брать без отдельного аудита конкретного стабильного тега. |

Источники: [v5.5.7](https://github.com/espressif/esp-idf/releases/tag/v5.5.7),
[v5.5](https://github.com/espressif/esp-idf/releases/tag/v5.5),
[политика поддержки](https://docs.espressif.com/projects/esp-idf/en/v5.5/esp32/versions.html),
[roadmap](https://github.com/espressif/esp-idf/blob/master/ROADMAP.md),
[6.0.3](https://github.com/espressif/esp-idf/releases/tag/v6.0.3),
[6.1.1](https://github.com/espressif/esp-idf/releases/tag/v6.1.1).
Эти версии 6.x — подтверждённые примеры серий, не утверждение о последних
patch-релизах. Переоценивать выбор при выявлении блокирующей ошибки.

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
[MSPI, v5.5.7](https://docs.espressif.com/projects/esp-idf/en/v5.5.7/esp32s3/api-guides/flash_psram_config.html),
[external RAM, v5.5.7](https://docs.espressif.com/projects/esp-idf/en/v5.5.7/esp32s3/api-guides/external-ram.html).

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
| I2C | Новый master driver, 100 kHz baseline, конечный timeout, единственный owner. Issue [#19173](https://github.com/espressif/esp-idf/issues/19173) открыт: на S3 при USB/DMA camera нагрузке вызов мог не вернуться до WDT; Espressif разъясняет software timeout. Не доказано для AS5600/5.5.7. Отдельная задача управления должна контролировать возраст последнего валидного sample, а аппаратный fail-safe — отключение при недоступном CPU. Не отключать watchdog. Проверить отрыв/восстановление I2C, SDA stuck, NVS writes. Async master экспериментальный; не нужен. |
| USB Serial/JTAG | При полном буфере без терминала логирование может задержаться до 50 ms; native USB исчезает при deep sleep или переназначении GPIO. USB-лог не в control path, UART fallback. |
| Wi-Fi / BIP | В 5.5.7 исправлен порядок IPN защищённых broadcast management frames; старые ESP AP/STA могут быть несовместимы после 256 кадров на IGTK. Все 4 платы с новой версией; тест на реальном роутере/AP с его PMF, переподключение при reboot, не отключать PMF ради теста. |
| TCP/TLS | Блокирующий esp_http_client в сетевой задаче, один persistent handle для обычного exchange, читать ответ полностью, закрывать/переустанавливать при ошибке; отдельный handle OTA. Проверить CA PEM, IP SAN, UTC/notBefore и 9999 expiry, timeouts, повтор hello/event ACK, отсутствие heap leak на тысячах reconnect. |
| OTA | Известный исторический [#13065](https://github.com/espressif/esp-idf/issues/13065) partial download; закрыт, не считаем дефектом 5.5.7. Начать с обычного streaming GET, SHA-256, native signature validation и rollback; Range/resume отключены на ESP до испытаний, сервер продолжает поддерживать Range. |

Источники: [ESP32-S3 SoC Errata v1.3](https://documentation.espressif.com/esp-chip-errata/en/latest/esp32s3/esp-chip-errata-en-master-esp32s3.pdf),
[совместимость ревизий](https://github.com/espressif/esp-idf/blob/master/COMPATIBILITY.md),
[USB Serial/JTAG 5.5.7](https://docs.espressif.com/projects/esp-idf/en/v5.5.7/esp32s3/api-guides/usb-serial-jtag-console.html),
[I2C 5.5](https://docs.espressif.com/projects/esp-idf/en/v5.5/esp32s3/api-reference/peripherals/i2c.html),
[HTTP client 5.5.7](https://docs.espressif.com/projects/esp-idf/en/v5.5.7/esp32s3/api-reference/protocols/esp_http_client.html),
[HTTPS OTA 5.5](https://docs.espressif.com/projects/esp-idf/en/v5.5/esp32s3/api-reference/system/esp_https_ota.html),
[OTA state/rollback](https://docs.espressif.com/projects/esp-idf/en/v5.5/esp32s3/api-reference/system/ota.html).

## 4. Воспроизводимость

Не устанавливать SDK на towerclock: он нужен на PC/CI для сборки.
На рабочем ПК установить через официальный EIM `eim install -i v5.5.7`
или `git clone -b v5.5.7 --recursive https://github.com/espressif/esp-idf.git esp-idf-v5.5.7`,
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
