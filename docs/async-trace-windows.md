# Локальная диагностическая сборка ESPAsync (Windows)

Только experiment/async-http, тестовая .144, ESP8266 core 3.1.2, NodeMCU v2. Не менять secrets.h, настройки платы, lwIP и другие контроллеры. Перед загрузкой безопасно изолировать двигатель. Команды выполнять в PowerShell из корня LuchClock. Не стирать flash.

## Подготовка

```powershell
git status --short
git switch experiment/async-http
git pull --ff-only
arduino-cli version
arduino-cli core list
arduino-cli lib list
```

Если arduino-cli отсутствует в PATH, остановиться и определить путь к CLI Arduino IDE или установить CLI 1.2.2. Проверить core 3.1.2, ESP Async TCP 2.0.0 и ESP Async WebServer 3.12.1 от ESP32Async. При несовпадении не продолжать. Версии библиотек из CI закреплены по SHA в workflow; локальные версии из Library Manager не проверены побайтово. Проверить, что локальная конфигурация CLI видит те же библиотеки и core, что IDE.

В config.local.h оставить необходимые локальные настройки, включить:

```cpp
#define PROFILING_ENABLED true
#define PROFILING_EXPORT_ENABLED true
#define HTTP_ASYNC_PROBE true
#define HTTP_ASYNC_TRACE true
```

HTTP_TRANSPORT_PROBE удалить или false. Проверить идентичность настроек предыдущей сборке .144, включая SIMULATION_MODE и secrets.h.

## Компиляция без загрузки

```powershell
$build = Join-Path $env:LOCALAPPDATA ("LuchClock-builds\async-trace-" + (Get-Date -Format "yyyyMMdd-HHmmss"))
New-Item -ItemType Directory -Path $build -ErrorAction Stop | Out-Null
arduino-cli compile --fqbn esp8266:esp8266:nodemcuv2 --warnings all --build-property 'compiler.c.elf.extra_flags=-Wl,--wrap=tcp_rst,--wrap=tcp_abort' --build-path "$build" .
if ($LASTEXITCODE -ne 0) { throw "Compile failed" }
Get-ChildItem $build -File | Where-Object Extension -in '.elf','.bin','.map'
git rev-parse HEAD
$build
```

Проверить выбранные версии библиотек и параметры платы в выводе компиляции. Если предыдущая сборка использовала нестандартные board options, согласовать их до загрузки.

Найти nm в стандартном каталоге Arduino15 (при нестандартном data directory использовать путь из arduino-cli config dump):

```powershell
$nm = Get-ChildItem "$env:LOCALAPPDATA\Arduino15\packages\esp8266\tools" -Filter xtensa-lx106-elf-nm.exe -Recurse | Select-Object -First 1
if (-not $nm) { throw "nm not found" }
$elf = Get-Item (Join-Path $build 'LuchClock.ino.elf')
$symbols = & $nm.FullName $elf.FullName
if ($LASTEXITCODE -ne 0) { throw "nm failed" }
foreach ($name in '__wrap_tcp_rst','__wrap_tcp_abort') {
    if (-not ($symbols -match " [Tt] $name$")) { throw "Missing $name" }
}
$symbols | Set-Content (Join-Path $build 'symbols.txt')
Get-FileHash (Join-Path $build 'LuchClock.ino.bin'), $elf.FullName
```

Сохранить каталог. ELF может содержать локальные секреты: не публиковать его в GitHub и не передавать без необходимости; предпочтительно декодировать PC локально через xtensa-lx106-elf-addr2line -f -C -e <elf> <pc>.

## Загрузка и тест

После проверки компиляции и согласования COM-порта, безопасного состояния стенда и board options загрузить именно собранный BIN через arduino-cli upload --fqbn esp8266:esp8266:nodemcuv2 --port COMx --input-dir "$build" . (COMx заменить). Не компилировать заново через IDE. Serial 115200. Проверить старт async probe и GET /api/profiling. Затем три окна Chrome, Edge через ~30 с, Wireshark capture filter host 192.168.21.144, полный Serial log:

```powershell
python -u tools/profiling/collect.py 192.168.21.144 --duration 120 --interval 1 --label async-trace-144
```

Сохранить samples.jsonl, pcapng, Serial log, локальный ELF и хеши. Проверить dropped, сопоставить port/seq/ack и декодированные PC. Отсутствие wrapper trace не исключает внутренние вызовы lwIP. Windows-процедура пока не испытана; CI проверяет эквивалентный linker flag на Linux, не локальную загрузку.

## Дополнительный эксперимент ACK/RTO (Arduino IDE)

В config.local.h дополнительно `#define HTTP_ASYNC_TCP_DETAIL true`. В platform.local.txt заменить строку компоновщика на:

```text
compiler.c.elf.extra_flags=-Wl,--wrap=tcp_rst,--wrap=tcp_abort,--wrap=tcp_input,--wrap=tcp_rexmit_rto_prepare,--wrap=tcp_rexmit_rto_commit,--wrap=tcp_rexmit_fast
```

Перезапустить IDE, сначала Verify, проверить все шесть __wrap_ символов через nm и фактические вызовы через objdump. Для возврата к предыдущему эксперименту удалить HTTP_ASYNC_TCP_DETAIL и вернуть только два исходных wrap. Не оставлять глобальные flags для обычной сборки. Не публиковать локальный ELF. CI собирает обе диагностические конфигурации.

## Дополнительный эксперимент TX

Оставить предыдущие пять flags и добавить `#define HTTP_ASYNC_TCP_TX_DETAIL true`. Закрыть IDE, в platform.local.txt заменить строку на:

```text
compiler.c.elf.extra_flags=-Wl,--wrap=tcp_rst,--wrap=tcp_abort,--wrap=tcp_input,--wrap=tcp_rexmit_rto_prepare,--wrap=tcp_rexmit_rto_commit,--wrap=tcp_rexmit_fast,--wrap=tcp_output,--wrap=ip4_output_if
```

Перезапустить IDE, Verify, проверить 8 wrapper symbols и ссылку tcp_out.o -> ip4_output_if в SDK. Не загружать до проверки памяти/компоновки; двигатель изолирован. Для возврата к ACK/RTO удалить TX flag и последние два wrap. Не менять UI, таймауты, сеть или другие контроллеры. Запускать 600 с на активном рабочем столе со всеми четырьмя видимыми окнами, затем 60 с без браузеров. IP ERR_OK не доказывает физическую передачу.

## PHY boundary detail (Arduino IDE)

Keep six existing flags and add #define HTTP_ASYNC_PHY_DETAIL true.
Same eight linker wraps, board, libraries and Wi-Fi sleep mode as test 15.
Verify only before upload, inspect RAM/IRAM and ELF for phy_capture and eight
wrappers. After boot check [AT] kind 28 state 1; at RTO kind 27 state 1 with
nonzero RX/TX counts. If absent or state 0, do not interpret missing observations
as loss. Motor isolated. Repeat 600 s workload, close windows, capture 60 s more.
Label async-phy-144; save Serial, samples.jsonl, report.html, pcapng, exact local
ELF/map/bin (do not publish credentials). See 09-performance.md for fields.

## Persistent WebSocket experiment

Enable HTTP_ASYNC_WS_PROBE true in addition to the seven PHY flags; same eight
linker wraps. Compile first and check RAM/IRAM, no motor attached. Boot must
print [WS-PROBE] /api/probe/ws enabled. A: ordinary URL. B: URL with #ws-probe
fragment (e.g. http://192.168.21.144/#ws-probe); reload page after changing
fragment. Same browser polling and collector. Labels async-ws-control and
async-ws-persistent. Keep PCAP/Serial/samples/report for each separately.
Verify WebSocket handshake/frames in capture; do not call HTTP collector
latency WebSocket latency. See 09-performance.md for limits.
