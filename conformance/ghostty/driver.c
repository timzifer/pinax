// Applies terminal output to libghostty-vt and prints the state it leads to.
//
// Request:  u16 cols, u16 rows, u32 length (little endian), then the bytes.
// The bytes 0 1 c r in the input change the size to c columns and r rows.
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
                                1006, 1007, 1015, 1016, 1045, 2004, 2026, 2027, 0};
static const int ansi_modes[] = {2, 4, 12, 20, 0};

static bool mode_on(GhosttyTerminal t, int n, bool ansi) {
  GhosttyTerminalModeConfig m = {.mode = ghostty_mode_new(n, ansi)};
  ghostty_terminal_get(t, GHOSTTY_TERMINAL_DATA_MODE, &m);
  return m.value;
}

static void cell(GhosttyTerminal t, GhosttyPointTag where, const char *mark, int r, int c, int first);

static void dump(GhosttyTerminal t, int cols, int rows, bool doubt, bool hidden) {
  out_len = 0;
  uint16_t x = 0, y = 0;
  bool pending = false;
  GhosttyTerminalScreen scr = 0;
  ghostty_terminal_get(t, GHOSTTY_TERMINAL_DATA_CURSOR_X, &x);
  ghostty_terminal_get(t, GHOSTTY_TERMINAL_DATA_CURSOR_Y, &y);
  ghostty_terminal_get(t, GHOSTTY_TERMINAL_DATA_CURSOR_PENDING_WRAP, &pending);
  ghostty_terminal_get(t, GHOSTTY_TERMINAL_DATA_ACTIVE_SCREEN, &scr);
  if (doubt || hidden && scr != GHOSTTY_TERMINAL_SCREEN_ALTERNATE) put("unsure\n");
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
  for (int r = 0; r < rows; r++)
    for (int c = 0; c < cols; c++) cell(t, GHOSTTY_POINT_TAG_ACTIVE, "", r, c, c == 0);
  size_t held = 0;
  ghostty_terminal_get(t, GHOSTTY_TERMINAL_DATA_SCROLLBACK_ROWS, &held);
  put("history %zu\n", held);
  for (size_t r = 0; r < held; r++)
    for (int c = 0; c < cols; c++) cell(t, GHOSTTY_POINT_TAG_HISTORY, "h", r, c, c == 0);
}

static void cell(GhosttyTerminal t, GhosttyPointTag where, const char *mark, int r, int c, int first) {
  GhosttyGridRef ref = GHOSTTY_INIT_SIZED(GhosttyGridRef);
  GhosttyPoint pt = {.tag = where, .value = {.coordinate = {.x = c, .y = r}}};
  if (ghostty_terminal_grid_ref(t, pt, &ref) != GHOSTTY_SUCCESS) return;
  if (first) {
    GhosttyRow row;
    bool wrap = false;
    ghostty_grid_ref_row(&ref, &row);
    ghostty_row_get(row, GHOSTTY_ROW_DATA_WRAP, &wrap);
    if (wrap) put("%s%d wraps\n", mark, r);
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
  if (!n && !wide && !prot && !ulen && ghostty_style_is_default(&st)) return;
  put("%s%d,%d ", mark, r, c);
  for (size_t i = 0; i < n; i++) put("%s%X", i ? "+" : "", cps[i]);
  put(" w%d", wide);
  color(st.fg_color);
  color(st.bg_color);
  color(st.underline_color);
  put(" u%d %s%s%s%s%s%s%s%s%s %.*s\n", st.underline, st.bold ? "b" : "", st.faint ? "f" : "",
      st.italic ? "i" : "", st.blink ? "k" : "", st.inverse ? "v" : "", st.invisible ? "h" : "",
      st.strikethrough ? "s" : "", st.overline ? "o" : "", prot ? "p" : "", (int)ulen, uri);
}

// unsure reports whether Ghostty cannot be a reference for a reflow, because
// its two marks for wrapped lines contradict each other or because the line
// goes on in an empty row. It then joins lines that do not belong together.
// While the alternate screen hides the primary one, there is no way to tell.
static bool unsure(GhosttyTerminal t, int cols, int rows) {
  size_t held = 0;
  ghostty_terminal_get(t, GHOSTTY_TERMINAL_DATA_SCROLLBACK_ROWS, &held);
  bool before = false, gap = false;
  for (size_t y = 0; y < held + rows; y++) {
    bool wrap = false, cont = false, empty = true, last = false;
    for (int x = 0; x < cols; x++) {
      GhosttyGridRef ref = GHOSTTY_INIT_SIZED(GhosttyGridRef);
      GhosttyPoint pt = {.tag = GHOSTTY_POINT_TAG_SCREEN, .value = {.coordinate = {.x = x, .y = y}}};
      if (ghostty_terminal_grid_ref(t, pt, &ref) != GHOSTTY_SUCCESS) return true;
      if (x == 0) {
        GhosttyRow row;
        ghostty_grid_ref_row(&ref, &row);
        ghostty_row_get(row, GHOSTTY_ROW_DATA_WRAP, &wrap);
        ghostty_row_get(row, GHOSTTY_ROW_DATA_WRAP_CONTINUATION, &cont);
      }
      GhosttyCell cell;
      GhosttyCellContentTag tag = 0;
      GhosttyCellWide wide = 0;
      bool text = false;
      ghostty_grid_ref_cell(&ref, &cell);
      ghostty_cell_get(cell, GHOSTTY_CELL_DATA_CONTENT_TAG, &tag);
      ghostty_cell_get(cell, GHOSTTY_CELL_DATA_WIDE, &wide);
      ghostty_cell_get(cell, GHOSTTY_CELL_DATA_HAS_TEXT, &text);
      // The mark of a spacer is lost if another wide character comes after it.
      if (x == 0 && gap && wide == GHOSTTY_CELL_WIDE_WIDE) return true;
      last = !text && !wide;
      if (text || wide || tag == GHOSTTY_CELL_CONTENT_BG_COLOR_PALETTE || tag == GHOSTTY_CELL_CONTENT_BG_COLOR_RGB)
        empty = false;
      else {
        // An empty cell that has its background from the style is lost.
        GhosttyStyle st = GHOSTTY_INIT_SIZED(GhosttyStyle);
        ghostty_grid_ref_style(&ref, &st);
        if (st.bg_color.tag != GHOSTTY_STYLE_COLOR_NONE) return true;
      }
    }
    if (cont != before || (cont && empty)) return true;
    before = wrap;
    gap = wrap && last;
  }
  return false;
}

// Input events. With cols 0, rows is 1 for keys, 2 for the mouse and 3 for
// pasted text. The bytes are a u16 length, output that sets the modes, and the
// events; the response has a line with the encoding in hexadecimal for each.

static void hex(const char *b, size_t len) {
  for (size_t i = 0; i < len; i++) put("%02x", (uint8_t)b[i]);
  put("\n");
}

#define U16(p) ((p)[0] | (p)[1] << 8)

static void encode(int kind, const uint8_t *in, size_t len) {
  GhosttyTerminal t;
  if (len < 2 || ghostty_terminal_new(NULL, &t, 12, 6) != GHOSTTY_SUCCESS) exit(2);
  const uint8_t *p = in + 2 + U16(in), *end = in + len;
  ghostty_terminal_vt_write(t, in + 2, U16(in));
  static char b[1 << 16];
  size_t n;
  if (kind == 1) {
    GhosttyKeyEncoder enc;
    GhosttyKeyEvent e;
    ghostty_key_encoder_new(NULL, &enc);
    ghostty_key_event_new(NULL, &e);
    ghostty_key_encoder_setopt_from_terminal(enc, t);
    while (p < end) {
      ghostty_key_event_set_key(e, U16(p));
      ghostty_key_event_set_action(e, p[2]);
      ghostty_key_event_set_mods(e, U16(p + 3));
      ghostty_key_event_set_consumed_mods(e, U16(p + 5));
      ghostty_key_event_set_composing(e, p[7]);
      ghostty_key_event_set_unshifted_codepoint(e, U16(p + 8) | (uint32_t)U16(p + 10) << 16);
      ghostty_key_event_set_utf8(e, (const char *)p + 13, p[12]);
      n = 0;
      ghostty_key_encoder_encode(enc, e, b, sizeof b, &n);
      hex(b, n);
      p += 13 + p[12];
    }
    ghostty_key_event_free(e);
    ghostty_key_encoder_free(enc);
  } else if (kind == 2) {
    GhosttyMouseEncoder enc;
    GhosttyMouseEvent e;
    ghostty_mouse_encoder_new(NULL, &enc);
    ghostty_mouse_event_new(NULL, &e);
    ghostty_mouse_encoder_setopt_from_terminal(enc, t);
    GhosttyMouseEncoderSize size = {.size = sizeof size, .screen_width = 120, .screen_height = 120, .cell_width = 10, .cell_height = 20};
    ghostty_mouse_encoder_setopt(enc, GHOSTTY_MOUSE_ENCODER_OPT_SIZE, &size);
    bool on = true;
    ghostty_mouse_encoder_setopt(enc, GHOSTTY_MOUSE_ENCODER_OPT_TRACK_LAST_CELL, &on);
    for (; p < end; p += 8) {
      bool any = p[7];
      ghostty_mouse_encoder_setopt(enc, GHOSTTY_MOUSE_ENCODER_OPT_ANY_BUTTON_PRESSED, &any);
      ghostty_mouse_event_set_action(e, p[0]);
      if (p[1]) ghostty_mouse_event_set_button(e, p[1]);
      else ghostty_mouse_event_clear_button(e);
      ghostty_mouse_event_set_mods(e, p[2]);
      ghostty_mouse_event_set_position(e, (GhosttyMousePosition){(int16_t)U16(p + 3), (int16_t)U16(p + 5)});
      n = 0;
      ghostty_mouse_encoder_encode(enc, e, b, sizeof b, &n);
      hex(b, n);
    }
    ghostty_mouse_event_free(e);
    ghostty_mouse_encoder_free(enc);
  } else {
    bool bracketed = mode_on(t, 2004, false);
    n = 0;
    ghostty_paste_encode((char *)p, end - p, bracketed, b, sizeof b, &n);
    hex(b, n);
  }
  ghostty_terminal_free(t);
}

static void respond(void) {
  uint8_t n[4] = {out_len, out_len >> 8, out_len >> 16, out_len >> 24};
  fwrite(n, 1, 4, stdout);
  fwrite(out, 1, out_len, stdout);
  fflush(stdout);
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
    if (cols == 0) {
      out_len = 0;
      encode(rows, in, len);
      respond();
      continue;
    }
    GhosttyTerminal t;
    if (ghostty_terminal_new(NULL, &t, cols, rows) != GHOSTTY_SUCCESS) return 2;
    replies_len = 0;
    ghostty_terminal_set(t, GHOSTTY_TERMINAL_OPT_WRITE_PTY, (const void *)on_write);
    size_t done = 0;
    bool doubt = false, hidden = false;
    for (size_t i = 0; i + 3 < len; i++) {
      if (in[i] != 0 || in[i + 1] != 1) continue;
      ghostty_terminal_vt_write(t, in + done, i - done);
      GhosttyTerminalScreen scr = 0;
      ghostty_terminal_get(t, GHOSTTY_TERMINAL_DATA_ACTIVE_SCREEN, &scr);
      if (scr == GHOSTTY_TERMINAL_SCREEN_ALTERNATE) hidden = true;
      else doubt = doubt || unsure(t, cols, rows);
      cols = in[i + 2], rows = in[i + 3];
      ghostty_terminal_resize(t, cols, rows, 0, 0);
      done = i + 4, i += 3;
    }
    ghostty_terminal_vt_write(t, in + done, len - done);
    dump(t, cols, rows, doubt, hidden);
    ghostty_terminal_free(t);
    respond();
  }
  return 0;
}
