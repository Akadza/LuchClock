# The server identifies the signing key by SHA-256 of DER SubjectPublicKeyInfo.
# Derive this identifier from the key IDF will use, never from a network reply.
if(CONFIG_SECURE_BOOT OR CONFIG_BOOTLOADER_APP_ANTI_ROLLBACK OR CONFIG_SECURE_FLASH_ENC_ENABLED)
    message(FATAL_ERROR "The bench profile must not provision hardware security or anti-rollback eFuses")
endif()
if(CONFIG_SECURE_SIGNED_APPS_NO_SECURE_BOOT AND CONFIG_LUCH_AS5600)
    if(NOT CONFIG_SECURE_SIGNED_APPS_RSA_SCHEME OR NOT CONFIG_SECURE_SIGNED_ON_UPDATE_NO_SECURE_BOOT
       OR NOT CONFIG_BOOTLOADER_APP_ROLLBACK_ENABLE OR NOT CONFIG_SECURE_BOOT_BUILD_SIGNED_BINARIES)
        message(FATAL_ERROR "LuchClock requires software RSA signing, verification and rollback")
    endif()
    if(NOT IS_ABSOLUTE "${CONFIG_SECURE_BOOT_SIGNING_KEY}" OR NOT EXISTS "${CONFIG_SECURE_BOOT_SIGNING_KEY}")
        message(FATAL_ERROR "Set SECURE_BOOT_SIGNING_KEY to an external absolute signing key path")
    endif()
    find_program(OPENSSL_TOOL openssl REQUIRED)
    set(pub "${CMAKE_CURRENT_BINARY_DIR}/ota-public.der")
    set_property(DIRECTORY APPEND PROPERTY CMAKE_CONFIGURE_DEPENDS "${CONFIG_SECURE_BOOT_SIGNING_KEY}")
    execute_process(COMMAND "${OPENSSL_TOOL}" pkey -in "${CONFIG_SECURE_BOOT_SIGNING_KEY}" -passin pass:
                    -pubout -outform DER -out "${pub}" COMMAND_ERROR_IS_FATAL ANY)
    file(SHA256 "${pub}" fingerprint)
    target_compile_definitions(${COMPONENT_LIB} PRIVATE LUCH_OTA_SPKI="${fingerprint}")
endif()
