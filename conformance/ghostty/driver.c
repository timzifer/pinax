// Applies terminal output to libghostty-vt and prints the state it leads to.
//
// Request:  u16 cols, u16 rows, u32 length (little endian), then the bytes.
// Response: u32 length, then the dump as text. conformance/dump.go writes the
// same format for pinax.
#include <ghostty/vt.h>
#include <stdarg.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static char *out;
static size_t out_len, out_cap;

static void put(const char *fmt, ...) {
  if (out_cap - out_len < 512) out = realloc(out, out_cap = out_cap * 2 + 4096);
  va_list ap;
  va_start(ap, fmt);
  out_len += vsnprintf(out + out_len, out_cap - out_len, fmt, ap);
  va_end(ap);
}

static char *replies;
static size_t replies_len, replies_cap;

static void on_write(GhosttyTerminal t, void *u, const uint8_t *data, size_t len) {
  (void)t; (void)u;
  if (replies_cap - replies_len < len)
    replies = realloc(replies, replies_cap = (replies_cap + len) * 2);
  memcpy(replies + replies_len, data, len);
  replies_len += len;
}

static void color(GhosttyStyleColor c) {
  switch (c.tag) {
  case GHOSTTY_STYLE_COLOR_PALETTE: put(" p%d", c.value.palette); break;
  case GHOSTTY_STYLE_COLOR_RGB:
    put(" #%02x%02x%02x", c.value.rgb.r, c.value.rgb.g, c.value.rgb.b); break;
  default: put(" -");
  }
}

static const int dec_modes[] = {1, 5, 6, 7, 9, 12, 25, 45, 66, 69, 1000, 1002, 1003, 1004, 1005,
                                1006, 1007, 1015, 1016, 1045, 2004, 2026, 0};
static const int ansi_modes[] = {2, 4, 12, 20, 0};

static bool mode_on(GhosttyTerminal t, int n, bool ansi) {
  GhosttyTerminalModeConfig m = {.mode = ghostty_mode_new(n, ansi)};
  ghostty_terminal_get(t, GHOSTTY_TERMINAL_DATA_MODE, &m);
  return m.value;
}

static void dump(GhosttyTerminal t, int cols, int rows) {
  out_len = 0;
  uint16_t x = 0, y = 0;
  bool pending = false;
  GhosttyTerminalScreen scr = 0;
  ghostty_terminal_get(t, GHOSTTY_TERMINAL_DATA_CURSOR_X, &x);
  ghostty_terminal_get(t, GHOSTTY_TERMINAL_DATA_CURSOR_Y, &y);
  ghostty_terminal_get(t, GHOSTTY_TERMINAL_DATA_CURSOR_PENDING_WRAP, &pending);
  ghostty_terminal_get(t, GHOSTTY_TERMINAL_DATA_ACTIVE_SCREEN, &scr);
  put("cursor %d %d pending=%d alt=%d\n", y, x, pending, scr == GHOSTTY_TERMINAL_SCREEN_ALTERNATE);
  put("modes");
  for (const int *m = dec_modes; *m; m++) {
    if (mode_on(t, *m, false)) put(" ?%d", *m);
  }
  for (const int *m = ansi_modes; *m; m++) {
    if (mode_on(t, *m, true)) put(" %d", *m);
  }
  put("\nreplies ");
  for (size_t i = 0; i < replies_len; i++) put("%02x", (unsigned char)replies[i]);
  put("\n");
  for (int r = 0; r < rows; r++) {
    for (int c = 0; c < cols; c++) {
      GhosttyGridRef ref = GHOSTTY_INIT_SIZED(GhosttyGridRef);
      GhosttyPoint pt = {.tag = GHOSTTY_POINT_TAG_ACTIVE, .value = {.coordinate = {.x = c, .y = r}}};
      if (ghostty_terminal_grid_ref(t, pt, &ref) != GHOSTTY_SUCCESS) continue;
      if (c == 0) {
        GhosttyRow row;
        bool wrap = false;
        ghostty_grid_ref_row(&ref, &row);
        ghostty_row_get(row, GHOSTTY_ROW_DATA_WRAP, &wrap);
        if (wrap) put("%d wraps\n", r);
      }
      GhosttyCell cell;
      ghostty_grid_ref_cell(&ref, &cell);
      GhosttyCellContentTag tag = 0;
      GhosttyCellWide wide = 0;
      bool prot = false;
      ghostty_cell_get(cell, GHOSTTY_CELL_DATA_CONTENT_TAG, &tag);
      ghostty_cell_get(cell, GHOSTTY_CELL_DATA_WIDE, &wide);
      ghostty_cell_get(cell, GHOSTTY_CELL_DATA_PROTECTED, &prot);
      GhosttyStyle st = GHOSTTY_INIT_SIZED(GhosttyStyle);
      ghostty_style_default(&st);
      uint32_t cps[64];
      size_t n = 0;
      if (tag == GHOSTTY_CELL_CONTENT_BG_COLOR_PALETTE) {
        st.bg_color.tag = GHOSTTY_STYLE_COLOR_PALETTE;
        ghostty_cell_get(cell, GHOSTTY_CELL_DATA_COLOR_PALETTE, &st.bg_color.value.palette);
      } else if (tag == GHOSTTY_CELL_CONTENT_BG_COLOR_RGB) {
        st.bg_color.tag = GHOSTTY_STYLE_COLOR_RGB;
        ghostty_cell_get(cell, GHOSTTY_CELL_DATA_COLOR_RGB, &st.bg_color.value.rgb);
      } else {
        ghostty_grid_ref_style(&ref, &st);
        ghostty_grid_ref_graphemes(&ref, cps, 64, &n);
      }
      uint8_t uri[256];
      size_t ulen = 0;
      ghostty_grid_ref_hyperlink_uri(&ref, uri, sizeof uri, &ulen);
      if (n && cps[0] == 0) n = 0;
      if (!n && !wide && !prot && !ulen && ghostty_style_is_default(&st)) continue;
      put("%d,%d ", r, c);
      for (size_t i = 0; i < n; i++) put("%s%X", i ? "+" : "", cps[i]);
      put(" w%d", wide);
      color(st.fg_color);
      color(st.bg_color);
      color(st.underline_color);
      put(" u%d %s%s%s%s%s%s%s%s%s %.*s\n", st.underline, st.bold ? "b" : "", st.faint ? "f" : "",
          st.italic ? "i" : "", st.blink ? "k" : "", st.inverse ? "v" : "", st.invisible ? "h" : "",
          st.strikethrough ? "s" : "", st.overline ? "o" : "", prot ? "p" : "", (int)ulen, uri);
    }
  }
}

int main(void) {
  static uint8_t head[8];
  uint8_t *in = NULL;
  size_t cap = 0;
  while (fread(head, 1, 8, stdin) == 8) {
    int cols = head[0] | head[1] << 8, rows = head[2] | head[3] << 8;
    size_t len = head[4] | head[5] << 8 | head[6] << 16 | (size_t)head[7] << 24;
    if (len > cap) in = realloc(in, cap = len);
    if (fread(in, 1, len, stdin) != len) return 1;
    GhosttyTerminal t;
    if (ghostty_terminal_new(NULL, &t, cols, rows) != GHOSTTY_SUCCESS) return 2;
    replies_len = 0;
    ghostty_terminal_set(t, GHOSTTY_TERMINAL_OPT_WRITE_PTY, (const void *)on_write);
    ghostty_terminal_vt_write(t, in, len);
    dump(t, cols, rows);
    ghostty_terminal_free(t);
    uint8_t n[4] = {out_len, out_len >> 8, out_len >> 16, out_len >> 24};
    fwrite(n, 1, 4, stdout);
    fwrite(out, 1, out_len, stdout);
    fflush(stdout);
  }
  return 0;
}
