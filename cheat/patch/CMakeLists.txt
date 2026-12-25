add_files(
    tomoe_cheat.h
    tomoe_cheat.cpp
)

# cheat.cpp は openttd/src の外（tomoe/cheat/patch）に実体があり, symlink 経由で
# src/cheat に見えている. bot/bridge と同じく src/ を include パスに通し,
# cheat.cpp 側は #include "stdafx.h" のように ../ 無しで書く.
target_include_directories(openttd_lib PRIVATE ${CMAKE_SOURCE_DIR}/src)
