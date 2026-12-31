idf_component_register(SRCS "main.cpp" "hardware.cpp" "uplink.cpp" "network.cpp" "ota_client.cpp"
    REQUIRES app_update bootloader_support esp_partition mbedtls espressif__cjson
             clock_core esp_timer nvs_flash esp_driver_i2c esp_driver_gpio
             clock_link esp_http_client esp_app_format esp_hw_support esp_wifi esp_event esp_netif lwip)
include(${CMAKE_CURRENT_LIST_DIR}/ota_signing.cmake)
