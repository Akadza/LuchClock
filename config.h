#pragma once
#include "secrets.h"

#define FIRMWARE_VERSION "1.21-dev" // Версия прошивки — менять только здесь.
#define API_VERSION 1 // Версия внешнего контракта API.

// Имя конкретного контроллера. Менять здесь перед прошивкой каждой ESP.
#define DEVICE_NAME "LuchClock1"
// Сетевое имя: для четырёх ESP должно быть уникальным.
#define DEVICE_HOSTNAME "luchclock1"

// Веб-сервер
#define WEB_PORT 80

// Будущие функции
#define MAX_LOG_ENTRIES 20
#define SIMULATION_MODE true

// Минск: UTC+3
#define TIMEZONE_TZ "MSK-3"

// Серверы точного времени
#define NTP_SERVER_1 "pool.ntp.org"
#define NTP_SERVER_2 "time.google.com"

// Временные параметры находятся в src/system_settings.h
 // Local build overrides, not persisted in EEPROM.
#if __has_include("config.local.h")
#include "config.local.h"
#endif
#ifndef PROFILING_ENABLED
#define PROFILING_ENABLED false
#endif
#ifndef PROFILING_EXPORT_ENABLED
#define PROFILING_EXPORT_ENABLED false
#endif
#if PROFILING_EXPORT_ENABLED && !PROFILING_ENABLED
#error "Profiling export requires profiling collection"
#endif

#ifndef HTTP_TRANSPORT_PROBE
#define HTTP_TRANSPORT_PROBE false
#endif
#if HTTP_TRANSPORT_PROBE && !PROFILING_EXPORT_ENABLED
#error "HTTP transport probe requires profiling export"
#endif

#ifndef HTTP_ASYNC_PROBE
#define HTTP_ASYNC_PROBE false
#endif
#if HTTP_ASYNC_PROBE && !PROFILING_EXPORT_ENABLED
#error "Async HTTP probe requires profiling export"
#endif
#if HTTP_ASYNC_PROBE && HTTP_TRANSPORT_PROBE
#error "Select only one HTTP transport probe"
#endif
#define HTTP_READONLY_PROBE (HTTP_TRANSPORT_PROBE || HTTP_ASYNC_PROBE)

#ifndef HTTP_ASYNC_TRACE
#define HTTP_ASYNC_TRACE false
#endif
#if HTTP_ASYNC_TRACE && !HTTP_ASYNC_PROBE
#error "Async TCP trace requires async HTTP probe"
#endif

#ifndef HTTP_ASYNC_TCP_DETAIL
#define HTTP_ASYNC_TCP_DETAIL false
#endif
#if HTTP_ASYNC_TCP_DETAIL && !HTTP_ASYNC_TRACE
#error "TCP detail requires async trace"
#endif

#ifndef HTTP_ASYNC_TCP_TX_DETAIL
#define HTTP_ASYNC_TCP_TX_DETAIL false
#endif
#if HTTP_ASYNC_TCP_TX_DETAIL && !HTTP_ASYNC_TCP_DETAIL
#error "TCP TX detail requires ACK/RTO detail"
#endif

#ifndef HTTP_ASYNC_PHY_DETAIL
#define HTTP_ASYNC_PHY_DETAIL false
#endif
#if HTTP_ASYNC_PHY_DETAIL && !HTTP_ASYNC_TCP_TX_DETAIL
#error "PHY detail requires TCP TX detail"
#endif

#ifndef HTTP_ASYNC_WS_PROBE
#define HTTP_ASYNC_WS_PROBE false
#endif
#if HTTP_ASYNC_WS_PROBE && !HTTP_ASYNC_PHY_DETAIL
#error "Persistent WebSocket probe requires PHY detail"
#endif
