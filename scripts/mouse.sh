#!/bin/bash
# Mouse Remote Betty helper — kendalikan agen di PC Windows lewat Tailscale.
#
# Wajib diisi lewat environment (jangan tulis token/IP di berkas ini):
#   MOUSE_IP     IP Tailscale PC Windows, mis. 100.x.x.x
#   MOUSE_TOKEN  token unik dari tombol "Salin Token" di jendela agen
# Opsional:
#   MOUSE_PROXY  proxy HTTP bila jaringanmu membutuhkannya
#                (mis. dari VM Muse: ${HTTPS_PROXY%:*}:3130)
#
# Pakai:
#   mouse.sh ping|pos|windows|shot
#   mouse.sh click x=960 y=540 | rclick | dclick | move
#   mouse.sh drag x1=.. y1=.. x2=.. y2=.. | scroll x=.. y=.. n=-3
#   mouse.sh type "text=hello" | key "keys={ENTER}" | focus "title=Orion"
set -e
: "${MOUSE_IP:?isi MOUSE_IP dengan IP Tailscale PC Windows}"
: "${MOUSE_TOKEN:?isi MOUSE_TOKEN dengan token dari tombol Salin Token}"
BASE="http://${MOUSE_IP}:8765"
curl_args=(-s --max-time 30)
[ -n "${MOUSE_PROXY:-}" ] && curl_args+=(--proxy "$MOUSE_PROXY")
cmd=${1:?perintah kosong, contoh: mouse.sh ping}; shift
if [ "$cmd" = shot ]; then
  curl "${curl_args[@]}" "$BASE/shot?token=${MOUSE_TOKEN}" -o /tmp/win-shot.png
  echo /tmp/win-shot.png
else
  args=(); for a in "$@"; do args+=(--data-urlencode "$a"); done
  curl "${curl_args[@]}" -G "$BASE/$cmd" --data-urlencode "token=${MOUSE_TOKEN}" "${args[@]}"; echo
fi
