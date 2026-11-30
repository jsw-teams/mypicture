cmake_minimum_required(VERSION 3.24)
project(mypicture_native C)

set(CMAKE_C_STANDARD 17)
set(CMAKE_C_STANDARD_REQUIRED ON)
set(CMAKE_C_EXTENSIONS OFF)

set(CIVETWEB_BUILD_TESTING OFF CACHE BOOL "" FORCE)
set(CIVETWEB_ENABLE_SERVER_EXECUTABLE OFF CACHE BOOL "" FORCE)
set(CIVETWEB_ENABLE_CXX OFF CACHE BOOL "" FORCE)
set(CIVETWEB_ENABLE_SSL OFF CACHE BOOL "" FORCE)
set(CIVETWEB_ENABLE_HTTP2 OFF CACHE BOOL "" FORCE)
set(CIVETWEB_ENABLE_WEBSOCKETS OFF CACHE BOOL "" FORCE)
set(CIVETWEB_SERVE_NO_FILES ON CACHE BOOL "" FORCE)
set(CIVETWEB_DISABLE_CGI ON CACHE BOOL "" FORCE)
set(CIVETWEB_THREAD_STACK_SIZE 262144 CACHE STRING "" FORCE)

include(FetchContent)
FetchContent_Declare(civetweb
  GIT_REPOSITORY https://github.com/civetweb/civetweb.git
  GIT_TAG 588860e30721bf5453b0440c390865a8e85dcae5
  GIT_SHALLOW FALSE
  PATCH_COMMAND ${CMAKE_COMMAND} -DSOURCE_DIR=<SOURCE_DIR> -P ${CMAKE_CURRENT_SOURCE_DIR}/patches/patch-civetweb-request-headers.cmake
)
FetchContent_MakeAvailable(civetweb)

find_package(Threads REQUIRED)
find_package(SQLite3 REQUIRED)
if(TARGET SQLite3::SQLite3)
  set(MP_SQLITE3_TARGET SQLite3::SQLite3)
elseif(TARGET SQLite::SQLite3)
  set(MP_SQLITE3_TARGET SQLite::SQLite3)
else()
  message(FATAL_ERROR "FindSQLite3 did not provide a supported imported target")
endif()
find_package(CURL REQUIRED)
find_package(OpenSSL REQUIRED COMPONENTS Crypto)
find_package(json-c CONFIG QUIET)
if(TARGET json-c::json-c)
  set(MP_JSONC_TARGET json-c::json-c)
else()
  find_package(PkgConfig REQUIRED)
  pkg_check_modules(JSONC REQUIRED IMPORTED_TARGET json-c)
  set(MP_JSONC_TARGET PkgConfig::JSONC)
endif()

add_executable(mypicture-native
  src/main.c
  src/config.c
  src/database.c
  src/telegram.c
  src/cache.c
  src/upload.c
  src/server.c
)
target_include_directories(mypicture-native PRIVATE ${civetweb_SOURCE_DIR}/include)
target_link_libraries(mypicture-native PRIVATE
  civetweb-c-library
  ${MP_SQLITE3_TARGET}
  CURL::libcurl
  OpenSSL::Crypto
  ${MP_JSONC_TARGET}
  Threads::Threads
)
target_compile_definitions(mypicture-native PRIVATE _FILE_OFFSET_BITS=64)
if(CMAKE_C_COMPILER_ID MATCHES "GNU|Clang")
  target_compile_options(mypicture-native PRIVATE -Wall -Wextra -Wpedantic -Wconversion -Wshadow)
endif()
