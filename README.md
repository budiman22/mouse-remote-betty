# Mouse Remote Betty v4.8 (.exe)

Agen kecil untuk Windows: Betty bisa menggerakkan mouse, mengetik, dan
melihat layar PC lewat Tailscale, sementara pemilik PC bekerja dengan
tangannya sendiri. Satu berkas `MouseRemoteBetty-v4.8.exe`, tidak perlu
instalasi, tidak ada jendela hitam.

## Cara pakai

1. Pastikan Tailscale di PC Windows menyala dan sudah login.
2. **Tutup Mouse Remote versi lama (v3) dulu** — portnya sama (8765),
   dua-duanya tidak bisa jalan bersamaan. Jendela v4.8 akan memberi tahu
   kalau port masih dipakai; tutup v3 lalu klik **Coba Lagi**.
3. Klik dua kali `MouseRemoteBetty-v4.8.exe`. Jendela menampilkan status
   (jalan/belum), alamat `http://100.x.x.x:8765/`, dan aktivitas terakhir.
4. **Jalan sendiri saat Windows login menyala secara bawaan** sejak
   pertama kali dijalankan (seperti Tailscale): sesudah PC mati lalu
   dinyalakan dan login, agen langsung jalan diam-diam di tray.
   Hilangkan centang **Jalan sendiri saat Windows login** untuk
   mencopotnya; pilihan itu diingat dan tidak ditimpa lagi.
5. **Shortcut Desktop** `Mouse Remote Betty v4.8` dibuat otomatis pada
   jalan pertama versi ini; shortcut versi lama di Desktop dihapus
   otomatis, jadi selalu tinggal satu. Tombol **Buat Shortcut di
   Desktop** di jendela utama membuatnya lagi / memperbaruinya bila
   .exe dipindah.
   Menghapus shortcut tidak membuatnya muncul lagi sendiri.
6. **Menutup jendela tidak menghentikan agen** — jendela hanya
   menyembunyi ke ikon tray di pojok kanan bawah, dekat jam.
   Klik ikon tray untuk membuka/menyembunyikan jendela. Bila ikon tray
   hilang, klik shortcut Desktop atau panggil endpoint `/show`. Berhenti sungguhan:
   klik tombol **Hentikan** di jendela utama (ada konfirmasi), atau
   klik kanan ikon tray, pilih **Hentikan**. Menu tray juga
   menampilkan status jalan/belum.

## Token

- Token unik per komputer, **tidak ditampilkan** di jendela.
  Klik **Salin Token** untuk menyalinnya, lalu berikan hanya ke Betty /
  AI agent yang dipercaya.
- Token lama v3 di `%LOCALAPPDATA%\MouseRemoteBetty\token.txt` dipakai
  lagi otomatis (juga dicari di samping .exe dan beberapa tempat lain),
  jadi pasangan yang sudah ada tetap jalan tanpa token baru. Jendela
  menampilkan token mana yang dipakai, dan `/ping` melaporkan
  `token=lama` atau `token=baru`. Berkas token lama yang tidak terbaca
  tidak akan ditimpa; token baru disimpan sebagai `token-v4.txt`.
- Screenshot memakai DIB section (`CreateDIBSection`): piksel dibaca
  langsung dari memori sesudah `BitBlt`, tanpa `GetDIBits` (jalur itu
  terbukti gagal di PC pemilik 2026-12-31: 0 baris, last-error 0).
  `GetDIBits` bottom-up hanya jadi cadangan bila DIB section gagal.
- Bila `/shot` gagal, balasannya HTTP 500 berisi sebabnya
  (`ERROR shot: ...`), bukan kosong.
- **Token Baru** mengganti token (ada konfirmasi dulu); token lama
  langsung tidak berlaku.

## Keamanan

- Hanya mendengarkan di IP Tailscale (100.64.0.0/10), port 8765 —
  tidak terbuka ke jaringan lokal biasa apalagi internet.
- Setiap perintah wajib membawa token yang benar di header
  `Authorization: Bearer <token>`; yang salah ditolak (403). Token di
  URL (`?token=...`) sejak v4.5 ditolak (400) supaya tidak tercatat di log.
- Rate limit per IP sumber: umum 50 permintaan/detik, `/shot` 5/detik;
  kelebihan dibalas 429. Server punya timeout baca/tulis.
- Parameter divalidasi ketat: koordinat harus di dalam layar, teks
  `/type` maks 2000 karakter, `/key` maks 500, judul `/focus` maks 200;
  yang salah dibalas 400, bukan diam-diam menjadi nol.
- Bila token baru gagal disimpan, agen **tidak menjalankan server** dan
  jendela menampilkan sebabnya — tidak ada token yang hanya hidup di
  memori lalu berubah sesudah restart.
- Kemampuan hanya: gerak/klik/drag/scroll mouse, ketik, screenshot,
  daftar jendela, fokus jendela. **Tidak ada kemampuan menghapus berkas**,
  menjalankan program, atau membaca isi disk.
- Satu salinan saja yang boleh jalan; membuka .exe kedua menampilkan jendela salinan yang sudah jalan (termasuk yang sembunyi di tray).
- Ikon tray diurus goroutine khusus, bukan utas jendela: Explorer
  yang sibuk/macet tidak bisa membuat jendela "Not responding"
  (cacat v4.7, diperbaiki v4.8).

## Protokol (sama dengan v3)

Semua permintaan `GET` dengan header `Authorization: Bearer <token>` (token di URL ditolak 400):

| Endpoint | Parameter | Balasan |
|---|---|---|
| `/ping` | — | `OK screen=1920x1080 token=lama tray=ada window=tampil version=4.8` |
| `/shot` | — | PNG layar utama |
| `/move` `/click` `/rclick` `/dclick` | `x`, `y` | `OK x=.. y=..` |
| `/drag` | `x1 y1 x2 y2` | `OK drag` |
| `/scroll` | `x y n` | `OK scroll` |
| `/type` | `text` | `OK` (sintaks SendKeys) |
| `/key` | `keys` | `OK` (mis. `{ENTER}`, `%{TAB}`, `^{s}`) |
| `/pos` | — | `OK x=.. y=..` |
| `/show` | — | `OK show Mouse Remote Betty v4.8` — paksa jendela agen tampil (pemulihan bila ikon tray hilang) |
| `/windows` | — | baris `pid<TAB>proses<TAB>judul` (jendela agen sendiri ikut, ditandai `[sembunyi di tray]` bila sembunyi) |
| `/focus` | `title` (potongan judul) | `OK focus <judul>` / `NOTFOUND` |

## Membangun dari sumber

Go murni, tanpa dependensi luar. Dari Linux/macOS/Windows:

Ikon Bengkel C komputer (`bengkel-c.ico`, multi-ukuran 16–256 dari
`~/workspace/ckom-profil/logo.png`) tertanam sebagai resource .exe
(`rsrc_windows_amd64.syso`); ikon yang sama dipakai jendela, tray, dan
shortcut Desktop. Membuat ulang .syso bila ikon berubah:
`rsrc -arch amd64 -ico bengkel-c.ico -o rsrc_windows_amd64.syso`
(github.com/akavel/rsrc).

```
cd v4
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-H windowsgui -s -w" -o MouseRemoteBetty-v4.8.exe .
go test ./...   # uji SendKeys, screenshot, auth header, rate limit, validasi
```

## Catatan jujur

- .exe ini **belum ditandatangani** (code signing berbayar), jadi Windows
  SmartScreen mungkin menampilkan peringatan "Windows protected your PC"
  saat pertama dibuka: klik **More info → Run anyway** bila yakin berkasnya
  dari Betty.
- Dibangun dan diuji logikanya di Linux (cross-compile); uji di Windows
  sungguhan masih perlu dilakukan sekali di PC pemilik untuk tiap versi
  baru sebelum dianggap terbukti (v4.4 terbukti 2026-12-31).
