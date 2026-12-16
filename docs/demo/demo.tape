# The terminal half of docs/demo.gif. record.sh runs it with VHS inside the container that
# docs/demo/Dockerfile builds, in a folder makedemo filled with a synthetic export.

Output "/out/terminal.mp4"

Set Shell bash
Set FontSize 20
Set Width 1300
Set Height 900
Set Padding 28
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

Type "takeout-receipt check --expect 21 \"
Enter
Type `  --takeout takeout/takeout-20261216T090000Z-1-001.zip --target "My Photos"`
Enter
Sleep 9s

Type "echo exit code $?"
Enter
Sleep 4s
