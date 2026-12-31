# LuchClock — OTA v1 (сервер и контракт прошивки)

Статус: серверная реализация, аппаратная интеграция ожидает ESP32-S3.
Это отдельный протокол, не команда `ping` из PROTOCOL.md. Существующий
HTTP Keep-Alive (200–1000 мс), SSE, Zabbix, журналы и пользовательский HTTP
:80 не меняются. OTA выполняется через тот же защищённый контроллерный
listener :8443, с индивидуальным Bearer и CA из DEVICE-ACCESS.md.
Никаких сертификатов на рабочих ПК. Не открывать загрузку образов и команды OTA через LAN HTTP; статус доступен только авторизованным администраторам.

## Решения

- Один и тот же подписанный app.bin для четырёх одинаковых N16R8;
  индивидуальные учетные данные и ID хранятся отдельно в NVS. Не
  вшивать разные токены в выпускаемый образ; первоначальное зачисление
  по USB, сохранение NVS при OTA. ESP самостоятельно решает, когда
  безопасно остановить/возобновить привод; сервер не управляет импульсами.
- Профиль `luchclock-esp32s3-v1`, CMake PROJECT_NAME=`luchclock`.
  Только приложение ESP32-S3, Secure Boot v2 RSA-3072, exponent 65537,
  подписанный образ с сектором подписи. SHA-256 всего файла проверяется
  отдельно от подписи. Нативная подпись Espressif, не собственная криптография.
  Приватный ключ подписания никогда не лежит на towerclock и не в Git.
  Публичный ключ отдельный от TLS CA; установщик прошивки в ESP проверяет
  подпись независимо от сервера. Для первого этапа не жечь eFuse; режим
  проверки подписанных приложений без аппаратного Secure Boot; физические
  атаки это не исключает. Решение о необратимом Secure Boot/flash encryption
  и eFuse anti-rollback — после стенда. Пока одинаковый secure_version;
  не увеличивать его автоматически.
- Разделы `ota_0`, `ota_1`, `otadata` обязательны. Разметку N16R8
  зафиксировать после выбора SDK, реальной платы и замера размера приложения.
  Сервер принимает максимум 8 МиБ (не обещает такой размер слота!);
  фактический размер неактивного app-раздела сообщает ESP. Сектор подписи и
  выравнивание входят в размер. OTA не обновляет bootloader, таблицу
  разделов, NVS или filesystem. Изменение разметки только на стенде по USB.
- Всегда ровно одно активное задание на все четыре контроллера.
  Сначала пилотный циферблат, после успешного самотеста и наблюдения
  оператор явно планирует следующий. Не активировать четыре сразу.
  Нет глобального таймера, который снимает блокировку при обрыве связи.
  После выдачи запрещено автоматическое отменение, при неопределённости
  статус сохраняется до подтверждения контроллера/ручной проверки.
- OTA хранится в отдельном SQLite-файле `ota/state.sqlite3`, а не в
  ограничиваемых журналах. WAL + FULL, busy timeout 3 s, транзакции,
  уникальный индекс на единственное активное задание. Нет отдельного
  процесса или СУБД. Метаданные/история в БД, образы в том же приватном
  каталоге как неизменяемые файлы по SHA256. Публикация через временный
  каталог, верификация espsecure, fsync, атомарное добавление файла, затем
  commit. После падения возможен лишний файл без записи, но не наоборот;
  повторный импорт безопасно проверяет его. SHA повторно проверяется при
  планировании, контроллер проверяет весь поток перед активацией.
- Защитные лимиты 32 выпуска (до 256 МиБ файлов) и 1000 заданий;
  status показывает последние 50, активное первым. При достижении лимита
  не удалять историю/образы автоматически. Архивирование и ротацию
  согласовать отдельно до достижения лимита. Быстрые данные не пишутся
  в SQLite OTA: poll 15 s, прогресс максимум раз в 5 s плюс переходы.
  Страница /ota и GET/HEAD /api/v1/ota — только чтение для администратора с действующей серверной сессией; без неё HTTP 401. На loopback :8080 и HTTPS-контроллерном listener этих браузерных маршрутов нет (404). Импорт/планирование через SSH с
  существующим доступом системного администратора. Browser UI не принимает
  .bin, команды прошивки или signing key через незашифрованный HTTP.

## ESP-IDF: проверенные ограничения и известные дефекты

- [OTA и rollback (ESP32-S3)](https://docs.espressif.com/projects/esp-idf/en/stable/esp32s3/api-reference/system/ota.html):
  новое приложение подтверждать **после** локальной самодиагностики,
  вызовом esp_ota_mark_app_valid_cancel_rollback. При сбое —
  esp_ota_mark_app_invalid_rollback_and_reboot. В новых IDF проверить
  отдельную опцию confirmation by app, не auto-confirm при старте.
  Следующее OTA запрещено до валидации предыдущего. Подтверждение нельзя
  ставить в зависимость от доступности сервера.
- [ESP HTTPS OTA](https://docs.espressif.com/projects/esp-idf/en/stable/esp32s3/api-reference/system/esp_https_ota.html):
  partial_http_download требует известного Content-Length, не chunked.
  Range позволяет ограничить буфер TLS (пример производителя — 4 KiB
  запрос и уменьшение RX TLS buffer с 16 KiB до 4 KiB, до 12 KiB
  экономии); это не гарантирует такую экономию на реальной конфигурации.
  Начать с обычного потокового GET, поддерживать Range с первого релиза.
  Повтор после разрыва и точные размер/Content-Range обязательны. Не
  считать переданные байты записанными во flash. При необходимости
  возобновление только средствами поддерживаемой версии IDF; выравнивание
  flash, offset и сохранность незавершённой записи проверить на стенде.
- [IDFGH-11993 / #13065](https://github.com/espressif/esp-idf/issues/13065):
  зарегистрирован дефект повреждения образа с partial_http_download,
  issue закрыт. Это не утверждение, что дефект есть в текущем SDK.
  Зафиксировать точный patch-release ESP-IDF, повторить сценарии Range
  и обрыва. Не включать оптимизацию по памяти до этих тестов.
- [Image format](https://docs.espressif.com/projects/esp-idf/en/stable/esp32s3/api-reference/system/app_image_format.html),
  [Secure Boot v2](https://docs.espressif.com/projects/esp-idf/en/stable/esp32s3/security/secure-boot-v2.html),
  [официальный espsecure](https://docs.espressif.com/projects/esptool/en/latest/esp32s3/espsecure/index.html):
  ESP32-S3 chip id 9, app descriptor фиксирован после 24+8 байт заголовков;
  app_elf_sha256 (ELF) и SHA256 .bin — разные значения. Проверять оба
  по назначению. Сервер вызывает официальный espsecure v5 с командой
  verify-signature --version 2 --keyfile public.pem app.bin. Точный
  SDK/espsecure и таблицу разделов закрепить при первом аппаратном релизе.
- Безопасный A/B относится к app. Обновление bootloader и partition table
  опасно при потере питания, не поддерживается нашим API.
  Flash операции и TLS не должны блокировать задачи часов/энкодеров;
  тестировать watchdog, фактическое потребление внутренней RAM/PSRAM,
  длительность flash erase, brownout и потерю Wi-Fi.
- У ESP основной обмен и отдельный HTTP/1.1 OTA client/task, не один
  общий заблокированный http_client_handle_t. Flash write и TLS buffer
  bounded; не скачивать образ целиком в RAM/PSRAM. Дешёвые poll 15 s,
  отчёт прогресса не чаще 5 s; переходы сразу. Нет редиректов,
  сжатия, передачи credentials на иной origin.

## Протокол

Версия OTA — 1, независима от версии основного протокола. JSON utf-8,
Content-Type application/json, лимит 16 KiB, строгие известные поля.
Все POST после hello, с текущим session_id, boot_id и firmware_version
как в hello. Сервер проверяет TLS/allowlist/Host/Bearer и session.
Дополнительный URL из сети никогда не принимается.

POST /api/v1/controllers/clock-1/ota/poll:

```json
{
 "protocol_version": 1,
 "session_id": "33333333333333333333333333333333",
 "boot_id": "11111111111111111111111111111111",
 "firmware_version": "1.0.0",
 "running_elf_sha256": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
 "profile": "luchclock-esp32s3-v1",
 "signing_key_sha256": "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
 "slot_bytes": 4194304,
 "secure_version": 0,
 "signed_updates": true,
 "rollback_enabled": true,
 "ready": true
}
```

Контроллер сообщает фактические compiled capabilities. Fingerprint
signing_key_sha256 — SHA256 DER SubjectPublicKeyInfo RSA public key,
закладывается при сборке, не путать с eFuse key digest. ready=true только
если есть рабочий предыдущий слот, локальное состояние OTA безопасно и
контроллер разрешает обновление (не работающий привод/другие условия).
Новый job: сервер проверяет профиль, ключ, secure_version, размер, оба
флага и ready. Уже установленный ELF — cancelled/already_installed.
Ответ `{"protocol_version":1,"job":null}`; при блокировке есть blocked.
Иначе job: job_id (случайные 128 бит), release (sha256, size_bytes,
firmware_version, elf_sha256, idf_version, profile, signing_key_sha256,
secure_version, imported_at), state, ack_sequence, download_path.
Периодически полученный тот же job_id — не команда обновиться повторно.
Перед flash/изменением boot partition сохранить job ID, release,
прошлый ELF, локальную фазу, номер отчёта и состояние в NVS; проверить
на старте, что предыдущая попытка не осталась незавершенной. При
перезапуске сервера hello получает новый session ID, job неизменен.
Если у ESP сохранилась незавершенная локальная запись, добавлять
`pending_job_id` в poll до её сверки. Для завершённого задания сервер
возвращает `receipt` (protocol_version, job_id, ack_sequence, state)
даже после нового boot/session и выдачи задания другой ESP. До очистки
локальной записи новое задание не выдаётся; неизвестный ID означает
`blocked: local_job_unknown`, требуются проверка и ручная сверка, а не
переустановка. При resolved контроллер подтверждает безопасное
локальное состояние перед очисткой записи. Это позволяет восстановить
состояние после потери последнего ACK и ещё одной перезагрузки.
Поскольку сервер не управляет мотором, готовность и локальный interlock
перепроверяются непосредственно перед записью/перезагрузкой.

GET/HEAD /api/v1/controllers/{id}/ota/jobs/{job}/image — только тому
контроллеру, для которого выдан активный job, offered/downloading.
Bearer обязателен при каждом GET/HEAD. Relative path от уже известного
HTTPS origin. 200 Content-Length (полный app.bin), 206 Content-Range /
Content-Length для одного диапазона, 416 для неверного; Accept-Ranges,
ETag=полный sha256 в кавычках; без chunked/редиректов/сжатия.
При временной busy (503) повторить с backoff, при обрыве не активировать
слот по неполному образу. Один поток одновременно, deadline 60 s,
отдельно от обычного exchange. Запрещены multipart ranges.

POST /api/v1/controllers/{id}/ota/report:

```json
{
 "protocol_version": 1,
 "session_id": "33333333333333333333333333333333",
 "boot_id": "11111111111111111111111111111111",
 "firmware_version": "1.0.0",
 "running_elf_sha256": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
 "job_id": "44444444444444444444444444444444",
 "sequence": 1,
 "state": "downloading",
 "bytes_written": 4096,
 "app_confirmed": false,
 "safe_to_release": false
}
```

Состояния: queued -> offered -> downloading -> verifying ->
rebooting -> validating -> succeeded. Ошибка: failed (старый ELF,
boot target очищен и старое приложение безопасно работает) или
rolled_back (новая загрузка со старым ELF после rollback). Для failed/
rolled_back обязательно code (ASCII <=31, например hash_mismatch,
selftest_failed), safe_to_release=true только после локальной
гарантии, что старое задание больше не может активироваться. При
неопределённости НЕ отправлять terminal status. Оператор может cancel
только queued; resolve только после физической проверки.
Для verifying/rebooting/validating/succeeded bytes_written=size_bytes;
download bytes — монотонный high-water mark, при повторном скачивании
не уменьшать его. Не передавать ESTIMATED progress вместо записанных
байтов. Для validating/succeeded требуется новый boot_id и ожидаемые
ELF и версия; succeeded только после esp_ota_mark_app_valid_cancel_rollback
и восстановления безопасной работы. app_confirmed=true и safe_to_release=true
обязательны. Нельзя считать HTTP 200 скачивания успехом прошивки.

Номер отчёта монотонен в рамках job, сохраняется независимо от boot и
телеметрии. ACK `{"protocol_version":1,"job_id":"...","ack_sequence":1,"state":"downloading"}`
только после SQLite commit. При потере ACK повторять тот же logical
report (session_id может измениться при hello), тот же sequence и
содержимое; сервер повторит ACK, изменённый payload с тем же номером
или более старый номер получит 409. Пропущенные промежуточные стадии
допустимы при доказательстве целевого/предыдущего ELF после reboot:
локальный rollback/подтверждение работают даже при выключенном сервере.
При серверном 409 session_required повторить hello; прочие conflict
требуют сверки с poll/локальной NVS-записью, не запуска новой прошивки.
400 invalid, 401/403 доступ, 404 unknown job, 503 temporary failure.
Отчёты и их подтверждения не влияют на ACK обычных событий ESP.

## Эксплуатация

Включить LUCHCLOCK_OTA_DIR=абсолютный приватный путь
(обычно /home/remchi/.local/share/luchclock/ota) в /etc/luchclock/lan.conf.
Сервер создаёт SQLite. Публичный signing-public.pem нужен только
до первого импорта. Не использовать ключ TLS CA в качестве signing key.
На платформе сборки создать и безопасно хранить отдельный подписывающий
ключ по документации Espressif; экспортировать публичную часть.
Перенести public.pem на towerclock, владельцем remchi, каталог 0700,
файл 0600. Официальный espsecure v5 установить в отдельном Python
venv на towerclock только когда будет первый подписанный app.bin.
Не устанавливать весь ESP-IDF на сервер для импорта.

```sh
cd ~/LuchClock/server
./build/luchclock-ota list
# только после получения настоящего образа и ключа:
./build/luchclock-ota import -file /absolute/signed-app.bin -espsecure /absolute/venv/bin/espsecure
./build/luchclock-ota schedule -device clock-1 -sha FULL_SHA256
./build/luchclock-ota list
# только перед выдачей:
./build/luchclock-ota cancel -job JOB_ID
# исключительно после физического подтверждения, что контроллер исправен
# и больше не может активировать старое задание:
./build/luchclock-ota resolve -job JOB_ID -verified-safe
```

Веб http://192.168.3.86/ota — наблюдение после входа администратора, не управление. Кнопка OTA скрыта до входа и после выхода; авторизация проверяется на каждом запросе страницы, JS и API, включая HEAD. Пассивный опрос OTA не продлевает срок бездействия сессии. Проверка без cookie: curl -i http://192.168.3.86/api/v1/ota (401). Локальное наблюдение по SSH: ./build/luchclock-ota list.
VM backup: каталог OTA (SQLite вместе с WAL/SHM или offline backup
при остановленном сервисе) и образы, отдельно приватные enrollment
и signing key вне VM. **Снапшот Proxmox не откатывает прошивку на ESP.**
После восстановления старого VM snapshot не включать OTA listener до
сверки всех контроллеров и незавершенных job по NVS. Не восстанавливать
только state.sqlite3 из живой WAL-базы. При отсутствии связи не снимать
блокировку по таймеру или удалением БД.

### Разработка с OTA

После первичной прошивки по USB (bootloader, partition table, NVS enrollment
и рабочее приложение с OTA/A-B) использовать OTA для обычных и тестовых
сборок приложения. Подпись, проверка образа, локальный самотест и правило
одного активного задания действуют и для тестовых версий; USB остаётся для
восстановления платы и изменений bootloader/разметки. Частые сборки
потребуют отдельного безопасного механизма ротации выпусков/истории:
текущие лимиты 32 выпуска и 1000 заданий не следует просто повышать.
Автоматизация подписания на рабочем компьютере, импорта по SSH и отправка
на выбранный стендовый контроллер — следующий этап, не реализован сейчас.

## Приёмка

Go тесты используют синтетический образ и тестовый subprocess verifier,
проверяют ограничения, auth, Range/HEAD, запрет параллельных задач,
повтор ACK, рестарт, rollback, неподтверждённый firmware. Это не тест
реального espsecure или загрузчика. Перед промышленным вводом:
выбор и фиксация SDK patch, тест официальным signed app и негативная
проверка подписи, четыре реальные платы; недоступность сервера во время
валидации, Wi-Fi разрыв в первом/последнем блоке, потеря питания до/после
выбора слота, повтор отчёта, зависание/ошибка самотеста, rollback,
маленький раздел, неверный chip/revision, corrupted bytes, restart
сервера, телеметрия 200 мс во время OTA, откат с проверкой NVS.
Не активировать следующие контроллеры до успешного пилота.
