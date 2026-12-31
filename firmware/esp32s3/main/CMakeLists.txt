idf_component_register(SRCS "main.cpp" "hardware.cpp" "network.cpp"
    REQUIRES clock_core esp_timer nvs_flash esp_driver_i2c esp_driver_gpio
             esp_wifi esp_event esp_netif lwip)
