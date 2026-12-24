#!/bin/bash
# Starts the app in an emulator and checks that it stays up and films.
# The emulator has no H.264 chip, so sending video needs a real phone.
set -euo pipefail
app=io.github.eternalteach.ihcam
out=${1:?output folder}
mkdir -p "$out"
adb install -r "$2"
for p in CAMERA RECORD_AUDIO POST_NOTIFICATIONS; do
  adb shell pm grant $app android.permission.$p 2>/dev/null || echo "no $p on this version"
done
adb logcat -c
adb shell am start -W -n $app/ihcam.app.MainActivity
sleep 20
adb exec-out screencap -p > "$out/scanning.png"
adb logcat -d > "$out/log.txt"

fail() { echo "FAIL: $*"; grep -E "AndroidRuntime|ihcam|FATAL" "$out/log.txt" | tail -40; exit 1; }
grep -q "FATAL EXCEPTION" "$out/log.txt" && fail "the app crashed"
adb shell pidof $app > /dev/null || fail "the app is not running"
adb shell dumpsys activity services $app > "$out/service.txt"
grep -q "isForeground=true" "$out/service.txt" || fail "the filming service is not in the foreground"
adb shell dumpsys media.camera > "$out/camera.txt"
grep -q "$app" "$out/camera.txt" || fail "the app does not hold the camera"

# The service must go on while the screen is off.
adb shell input keyevent KEYCODE_SLEEP
sleep 10
adb shell dumpsys media.camera | grep -q "$app" || fail "the camera was let go when the screen went off"
adb shell input keyevent KEYCODE_WAKEUP
sleep 5
adb logcat -d > "$out/log.txt"
grep -q "FATAL EXCEPTION" "$out/log.txt" && fail "the app crashed after the screen came on"
echo "the app runs, films and goes on with the screen off"
