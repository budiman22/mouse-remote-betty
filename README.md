# Mouse Remote Betty v4.5

Agen kecil untuk Windows: AI agent (Betty) bisa menggerakkan mouse,
mengetik, dan melihat layar PC lewat Tailscale, sementara pemilik PC
bekerja dengan tangannya sendiri — misalnya teknisi menyolder dan
mengukur, AI membuka skema dan mengoperasikan program programmer.

Satu berkas `MouseRemoteBetty-v4.5.exe`, tidak perlu instalasi, tidak ada
jendela hitam. Ditulis dengan Go murni, tanpa dependensi luar.

## Perilaku seperti Tailscale

- **Sekali pasang, jalan sendiri terus.** Jalan pertama, agen memasang
  dirinya jalan otomatis saat Windows login. Sesudah PC dimatikan,
  dinyalakan lagi, dan login, agen langsung siap diam-diam di tray —
  tidak ada yang perlu dibuka. Centang *Jalan sendiri saat Windows login*
  bisa dihilangkan; pilihan itu diingat.
- **Menutup jendela tidak menghentikan agen.** Tombol silang hanya
  menyembunyikan jendela ke ikon tray (ikon Bengkel C komputer, pojok
  kanan bawah dekat jam). Klik ikon tray untuk membuka jendela lagi.
- **Berhenti hanya lewat Hentikan**: tombol **Hentikan** di jendela utama
  (dengan konfirmasi), atau klik kanan ikon tray → **Hentikan**.
- **Shortcut Desktop** `Mouse Remote Betty v4.5` dibuat otomatis pada
  jalan pertama; tombol *Buat Shortcut di Desktop* membuatnya lagi bila
  .exe dipindah.
- Versi selalu terlihat di jendela (v4.5), dan tiap perbaikan memakai
  nama berkas berbeda supaya update-nya kelihatan.

Terbukti di PC pemilik 31 Desember 2026: sesudah restart dan login,
tanpa membuka apa pun, `ping` menjawab `version=4.4`, screenshot dan
posisi mouse terbaca.

## Cara pakai

1. Pastikan Tailscale di PC Windows menyala dan sudah login.
2. Tutup Mouse Remote versi lama dulu bila ada (portnya sama, 8765).
3. Klik dua kali `MouseRemoteBetty-v4.5.exe`. Jendela menampilkan status,
   alamat `http://100.x.x.x:8765/`, dan aktivitas terakhir.
4. Token unik per komputer tidak ditampilkan. Klik **Salin Token**, lalu
   berikan alamat + token hanya ke AI agent yang dipercaya. Token lama
   versi sebelumnya di `%LOCALAPPDATA%\MouseRemoteBetty\token.txt` dipakai
   lagi otomatis. **Token Baru** mengganti token; yang lama langsung mati.

## Keamanan

- Hanya mendengarkan di IP Tailscale (100.64.0.0/10), port 8765 — tidak
  terbuka ke jaringan lokal biasa apalagi internet.
- Setiap perintah wajib membawa token yang benar di header
  `Authorization: Bearer <token>`; yang salah ditolak (403). Token di
  URL (`?token=...`) sejak v4.5 ditolak (400) supaya tidak tercatat di log.
- Rate limit per IP sumber: umum 50 permintaan/detik, `/shot` 5/detik
  (kelebihan = 429); server punya timeout baca/tulis; parameter
  divalidasi ketat (koordinat di dalam layar, batas panjang teks),
  yang salah dibalas 400.
- Bila token baru gagal disimpan, agen tidak menjalankan server dan
  menampilkan sebabnya di jendela.
- Kemampuan hanya: gerak/klik/drag/scroll mouse, ketik, screenshot,
  daftar jendela, fokus jendela. **Tidak ada kemampuan menghapus berkas**,
  menjalankan program, atau membaca isi disk.
- Token adalah kredensial: jangan pernah mencetaknya di chat, log, atau
  berkas bersama.

## Protokol

Semua permintaan `GET` dengan header `Authorization: Bearer <token>` (token di URL ditolak 400):

| Endpoint | Parameter | Balasan |
|---|---|---|
| `/ping` | — | `OK screen=1920x1080 token=lama tray=ada version=4.5` |
| `/shot` | — | PNG layar utama |
| `/move` `/click` `/rclick` `/dclick` | `x`, `y` | `OK x=.. y=..` |
| `/drag` | `x1 y1 x2 y2` | `OK drag` |
| `/scroll` | `x y n` | `OK scroll` |
| `/type` | `text` | `OK` (sintaks SendKeys) |
| `/key` | `keys` | `OK` (mis. `{ENTER}`, `%{TAB}`, `^{s}`) |
| `/pos` | — | `OK x=.. y=..` |
| `/windows` | — | baris `pid<TAB>proses<TAB>judul` |
| `/focus` | `title` (potongan judul) | `OK focus <judul>` / `NOTFOUND` |

Bila `/shot` gagal, balasannya HTTP 500 berisi sebabnya, bukan kosong.

Helper sisi AI ada di `scripts/mouse.sh` (isi `MOUSE_IP` dan
`MOUSE_TOKEN` lewat environment). Cara kerja lengkap untuk AI agent ada
di `SKILL.md`.

## Membangun dari sumber

```
cd agent
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-H windowsgui -s -w" -o MouseRemoteBetty-v4.5.exe .
go test ./...
```

Ikon Bengkel C komputer (`bengkel-c.ico`) tertanam sebagai resource .exe
lewat `rsrc_windows_amd64.syso`; ikon yang sama dipakai jendela, tray,
dan shortcut Desktop. Membuat ulang .syso bila ikon berubah:
`rsrc -arch amd64 -ico bengkel-c.ico -o rsrc_windows_amd64.syso`
(github.com/akavel/rsrc).

## Catatan jujur

.exe ini **belum ditandatangani** (code signing berbayar), jadi Windows
SmartScreen mungkin menampilkan peringatan saat pertama dibuka:
**More info → Run anyway** bila yakin berkasnya dari sumber tepercaya.
Google Drive juga bisa memberi peringatan serupa untuk .exe buatan
sendiri yang belum ditandatangani; itu bukan berarti terinfeksi.

## Lisensi

MIT — lihat `LICENSE`.
