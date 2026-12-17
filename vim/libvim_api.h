/*
 * The part of libvim's C API that this binding uses: its declarations, written
 * out here so that the package compiles against this one file instead of a
 * copy of libvim's whole header tree (libvim.h includes vim.h, which includes
 * everything: over a hundred files).
 *
 * These are copies, so they can go out of step with the library they
 * describe, and the compiler that builds vimango cannot tell: it never sees
 * libvim's own headers. TestHeaderMatchesLibvim (header_test.go) can. It
 * compiles this file together with the fork's libvim.h, so a prototype that
 * differs does not compile, and compares the size and layout of every type
 * and the value of every constant. It runs whenever a checkout of the fork is
 * beside this repository, and scripts/build-libvim.sh runs it after every
 * build of libvim.a.
 *
 * To use something more of libvim: copy its declaration from the fork's
 * src/libvim.h below, add any type or constant to the checks in
 * header_test.go, and run the test.
 */
#ifndef VIMANGO_LIBVIM_API_H
#define VIMANGO_LIBVIM_API_H

#include <stddef.h>
#include <stdlib.h>

/*
 * Types. header_test.go defines VIMANGO_CHECK_AGAINST_LIBVIM after including
 * the real libvim.h, to check the prototypes below against the real types.
 */
#ifndef VIMANGO_CHECK_AGAINST_LIBVIM

typedef unsigned char char_u;
typedef long linenr_T; /* line number, 1-based */
typedef int colnr_T;   /* column, a 0-based byte offset */

typedef struct
{
  linenr_T lnum;
  colnr_T col;
  colnr_T coladd;
} pos_T;

typedef struct file_buffer buf_T; /* only ever held by pointer */
typedef struct window_S win_T;    /* only ever held by pointer */

typedef enum
{
  MSG_INFO,
  MSG_WARNING,
  MSG_ERROR,
} msgPriority_T;

typedef void (*VoidCallback)(void);
typedef void (*MessageCallback)(char_u *title, char_u *msg, msgPriority_T priority);

typedef struct
{
  pos_T start;
  pos_T end;
} searchHighlight_T;

typedef enum
{
  SPELL_ERROR_BAD,  /* word not recognized */
  SPELL_ERROR_CAPS, /* word should start with a capital */
  SPELL_ERROR_RARE, /* word is rarely used */
  SPELL_ERROR_LOCAL /* word is only used in another region */
} spellErrorType_T;

typedef struct
{
  linenr_T lnum;
  colnr_T col; /* bytes */
  int len;     /* bytes */
  spellErrorType_T type;
} spellError_T;

/* H, M and L: which line of the window CursorMoveScreenLineCallback is asked for. */
typedef enum
{
  MOTION_H,
  MOTION_L,
  MOTION_M,
} screenLineMotion_T;

typedef void (*CursorMoveScreenLineCallback)(screenLineMotion_T motion, int count, linenr_T startLine, linenr_T *destLine);

/* gj and gk: count screen lines in direction (FORWARD 1, BACKWARD -1) from
 * lnum, col; curswant is vim's wanted virtual column. */
typedef void (*CursorMoveScreenPositionCallback)(
    int direction, int count, linenr_T lnum, colnr_T cursor,
    colnr_T curswant,
    linenr_T *destLnum, colnr_T *destCol);

/* g0, gm and g$ (g^ asks for the start): which character of the screen line
 * holding lnum, col CursorMoveScreenColumnCallback is asked for. The answer
 * is a byte offset in the same line. */
typedef enum
{
  MOTION_SCREEN_START,
  MOTION_SCREEN_MIDDLE,
  MOTION_SCREEN_END,
} screenColumnMotion_T;

typedef void (*CursorMoveScreenColumnCallback)(
    screenColumnMotion_T motion, linenr_T lnum, colnr_T col, colnr_T *destCol);

/* What ScrollCallback is asked for: the window moved over the text, or the
 * line the cursor is on moved to a place in the window. */
typedef enum
{
  SCROLL_CURSOR_CENTERV, /* zz, z. */
  SCROLL_CURSOR_CENTERH,
  SCROLL_CURSOR_TOP,    /* zt, z<CR> */
  SCROLL_CURSOR_BOTTOM, /* zb, z- */
  SCROLL_CURSOR_LEFT,   /* zs */
  SCROLL_CURSOR_RIGHT,  /* ze */
  SCROLL_LINE_UP,       /* CTRL-E */
  SCROLL_LINE_DOWN,     /* CTRL-Y */
  SCROLL_HALFPAGE_DOWN, /* CTRL-D */
  SCROLL_HALFPAGE_UP,   /* CTRL-U */
  SCROLL_PAGE_DOWN,     /* CTRL-F, <PageDown> */
  SCROLL_PAGE_UP,       /* CTRL-B, <PageUp> */
  SCROLL_HALFPAGE_LEFT,  /* zL */
  SCROLL_HALFPAGE_RIGHT, /* zH */
  SCROLL_COLUMN_LEFT,    /* zl */
  SCROLL_COLUMN_RIGHT    /* zh */
} scrollDirection_T;

/* count is the one typed, except for CTRL-D and CTRL-U, where none typed is
 * 0, and the commands that put the cursor's line somewhere, where it is 1. */
typedef void (*ScrollCallback)(scrollDirection_T dir, long count);

/* ":s" with the "c" flag asks about one match: from byte col of lnum up to,
 * not including, byte endCol of endLnum; sub is the replacement as typed.
 * The answer is the key the user gave. */
typedef int (*SubstituteConfirmCallback)(linenr_T lnum, colnr_T col,
                                         linenr_T endLnum, colnr_T endCol,
                                         char_u *sub);

/* What a yank or a delete put in a register: the operator ('y', 'd', 'c'),
 * the register named with it (0 when none was), and the text. The lines are
 * the register's own and are read before the callback returns. */
typedef struct
{
  int op_char;
  int extra_op_char;
  int regname;
  int blockType; /* MCHAR, MLINE or MBLOCK */
  pos_T start;
  pos_T end;
  int numLines;
  char_u **lines;
} yankInfo_T;

typedef void (*YankCallback)(yankInfo_T *yankInfo);

/* Asked whenever a register is read, whichever it is. A true answer gives
 * the register's text: an array of lines, the array and each line from
 * malloc(), which vim keeps and frees. libvim takes the answer for "*, "+
 * and the unnamed register, and loses the memory for any other. */
typedef int (*ClipboardGetCallback)(int regname, int *num_lines, char_u ***lines, int *blockType);

/* What a register holds: characters, whole lines, a block. */
#define MCHAR 0
#define MLINE 1
#define MBLOCK 2

/* beginline()'s flags. */
#define BL_SOL 2 /* to the first non-blank if 'startofline', else keep the column */
#define BL_FIX 4 /* not onto the NUL of a line of blanks */

/* The direction of a motion. */
#define FORWARD 1
#define BACKWARD (-1)

/* What a function returning int for success returns. */
#define OK 1

/* vimGetMode's values. */
#define NORMAL 0x01
#define VISUAL 0x02
#define OP_PENDING 0x04
#define CMDLINE 0x08
#define INSERT 0x10
#define REPLACE (0x40 + INSERT)
#define VREPLACE (0x80 + 0x40 + INSERT)
#define NORMAL_BUSY (0x100 + NORMAL)
#define SELECTMODE 0x1000

#endif /* VIMANGO_CHECK_AGAINST_LIBVIM */

/* vim's globals. */
extern buf_T *curbuf;  /* the current buffer */
extern win_T *curwin;  /* the one window */
extern int restricted; /* restricted mode, as "vim -Z": no program is started */
extern int restart_edit; /* after CTRL-O in an insert: the insert to go back to ('I', 'A', 'R', 'V'), or 0 */

void vim_free(void *x);

/* vim's own: the virtual (screen) columns a character occupies, as vim counts
 * them -- 'tabstop', double-width characters. */
void getvcol(win_T *wp, pos_T *pos, colnr_T *start, colnr_T *cursor, colnr_T *end);

/* vim's own, for moving the cursor to another line as a scrolling command
 * does: the wanted column brought up to date, the cursor put at a virtual
 * column of its line, and at the start of its line. */
void update_curswant(void);
int coladvance(colnr_T wcol);
void beginline(int flags);

void vimInit(int argc, char **argv);

buf_T *vimBufferNew(int flags);
void vimBufferSetCurrent(buf_T *buf);
int vimBufferGetId(buf_T *buf);
long vimBufferGetLastChangedTick(buf_T *buf);
char_u *vimBufferGetLine(buf_T *buf, linenr_T lnum);
size_t vimBufferGetLineCount(buf_T *buf);
void vimBufferSetLines(buf_T *buf, linenr_T start, linenr_T end, char_u **lines, int count);
void vimUndoClear(buf_T *buf);

void vimInput(char_u *input);
void vimKey(char_u *key);
void vimExecute(char_u *cmd);
char_u *vimEval(char_u *str);
int vimGetMode(void);

pos_T vimCursorGetPosition(void);
void vimCursorSetPosition(pos_T pos);
colnr_T vimCursorGetColumnWant(void);

int vimVisualGetType(void);
void vimVisualGetRange(pos_T *startPos, pos_T *endPos);

char_u vimCommandLineGetType(void);
char_u *vimCommandLineGetText(void);
int vimCommandLineGetPosition(void);

void vimSetMappingsEnabled(int enabled);
int vimInputPending(void);
void vimInputTimeout(void);
void vimInterrupt(void);
void vimSetFileWritesEnabled(int enabled);
void vimSetMessageCallback(MessageCallback messageCallback);
void vimSetYankCallback(YankCallback callback);
void vimSetClipboardGetCallback(ClipboardGetCallback callback);

void vimSetCursorMoveScreenLineCallback(CursorMoveScreenLineCallback cursorMoveScreenLineCallback);
void vimSetCursorMoveScreenPositionCallback(CursorMoveScreenPositionCallback cursorMoveScreenPositionCallback);
void vimSetCursorMoveScreenColumnCallback(CursorMoveScreenColumnCallback cursorMoveScreenColumnCallback);
void vimSetScrollCallback(ScrollCallback callback);

pos_T *vimSearchGetMatchingPair(int initc);
char_u *vimSearchGetPattern(void);
void vimSearchGetHighlights(buf_T *buf, linenr_T start_lnum, linenr_T end_lnum,
                            int *num_highlights, searchHighlight_T **highlights);
int vimSearchGetHighlightEnabled(void);

void vimSpellGetErrors(buf_T *buf, linenr_T start_lnum, linenr_T end_lnum,
                       int *num_errors, spellError_T **errors);
int vimSpellGetSuggestions(char_u **badWord, int *num_suggestions, char_u ***suggestions);
void vimSetSpellSuggestCallback(VoidCallback callback);

void vimSetSubstituteConfirmCallback(SubstituteConfirmCallback callback);

#endif /* VIMANGO_LIBVIM_API_H */
