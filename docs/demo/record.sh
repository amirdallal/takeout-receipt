#!/bin/sh
# Records docs/demo.gif inside the container docs/demo/Dockerfile builds. Not meant to run on
# its own: it expects takeout-receipt on PATH and the synthetic data in /demo.
set -eu

mkdir -p /out
cd /demo

# 1. The terminal: VHS types the commands and records the real output.
vhs /src/demo.tape

# 2. The report that run wrote, opened in a browser at a phone's layout: a 560-pixel-wide page
# drawn at 1.714286x, so the screenshot is 960 pixels wide, the same as the terminal.
chromium --headless=new --no-sandbox --disable-gpu --hide-scrollbars \
	--force-device-scale-factor=1.714286 --window-size=560,4000 \
	--screenshot=/out/report.png file:///demo/takeout-receipt.html 2>/dev/null

# 3. One GIF: the terminal, then the report through a window as high as the terminal: 7 s on the
# top (the answer and the lost photo), then 7 s on "Items found", where IMG_0112.jpg is listed
# under its new name. FOUND is that section's place on the page for makedemo's data; if the
# report's layout changes, look at the last frames and move it.
FOUND=5322
ffmpeg -loglevel error -y \
	-i /out/terminal.mp4 \
	-loop 1 -framerate 10 -t 14 -i /out/report.png \
	-filter_complex "
		[0:v]fps=10,scale=960:1300,setsar=1[a];
		[1:v]crop=960:1300:0:'if(lt(t,7),0,$FOUND)',setsar=1,format=yuv420p[b];
		[a][b]concat=n=2:v=1,split[x][y];
		[x]palettegen=max_colors=64:stats_mode=full[p];
		[y][p]paletteuse=dither=none:diff_mode=rectangle" \
	/out/demo.gif
