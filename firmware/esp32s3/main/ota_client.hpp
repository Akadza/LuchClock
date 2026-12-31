#pragma once
#include "luch/controller.hpp"

namespace bench::ota {
void init();
void bootFailure();
// Called only by the owner of the actuator before processing commands.
bool control(const luch::Controller& controller);
// Credentials must have static storage. The IDs are copied by value.
void session(const char* device,const char* auth,const char* ca,const char* boot,const char* id);
}
