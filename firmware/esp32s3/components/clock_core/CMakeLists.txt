# The same portable integer math is built by Arduino, the native runner and IDF.
idf_component_register(SRCS "console.cpp" "controller.cpp" "observation.cpp" "group.cpp" INCLUDE_DIRS "include" "../../../../src/encoder")
