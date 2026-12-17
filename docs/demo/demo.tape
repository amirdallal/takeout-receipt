# The terminal half of docs/demo.gif. record.sh runs it with VHS inside the container that
# docs/demo/Dockerfile builds, in a folder makedemo filled with a synthetic export.
#
# Sized for a phone: a 63-column terminal in a 960-pixel frame. GitHub shows the GIF about
# 360 pixels wide on a phone, so the 24-pixel font is drawn about 9 pixels high there.

Output "/out/terminal.mp4"

Set Shell bash
Set FontSize 24
Set Width 960
Set Height 1300
Set Padding 24
Set TypingSpeed 45ms
Set Theme "GitHub Dark"

Hide
Type "export PS1='$ ' PS2='> ' && clear"
Enter
Sleep 500ms
Show

Sleep 1s
Type "ls takeout"
Enter
Sleep 2s
Type `ls "My Photos/2023" | wc -l`
Enter
Sleep 2s
Type "clear"
Enter
Sleep 500ms

Type "takeout-receipt check \"
Enter
Type "  --expect 21 \"
Enter
Type "  --takeout takeout/*-001.zip \"
Enter
Type `  --target "My Photos"`
Enter
Sleep 9s

Type "echo exit code $?"
Enter
Sleep 7s
