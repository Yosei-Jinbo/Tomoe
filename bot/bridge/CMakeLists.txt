add_files(
    bot.h
    bot.cpp
)

# bot.cpp は openttd/src の外（tomoe/bot/bridge）に実体があり, symlink 経由で
# src/bot に見えている. GCC は実体の場所を基準に "../" を解決するため, OpenTTD
# 作法の #include "../stdafx.h" が壊れる. そこで src/ を include パスに通し,
# bot.cpp 側は #include "stdafx.h" のように ../ 無しで書く.
target_include_directories(openttd_lib PRIVATE ${CMAKE_SOURCE_DIR}/src)