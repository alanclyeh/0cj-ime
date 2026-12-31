#ifndef ZC_ZHCONV_H
#define ZC_ZHCONV_H
#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

// 回傳新配置的簡體 UTF-8 字串，由呼叫者 free。無效輸入或配置失敗時回傳 NULL。
// pins 依 Unicode 字元位置指定固定輸出，0 表示交給字典。可用 NULL, 0 不指定。
char *zc_tw2s(const char *text, const uint32_t *pins, size_t count);

// 依序取出會轉成簡體字 simplified 的繁體字，*row 從 0 開始，沒有時回傳 false。
bool zc_next_traditional(size_t *row, const char *simplified, char out[5]);
#endif
