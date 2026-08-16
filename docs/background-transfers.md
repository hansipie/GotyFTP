# Background Transfers

GotyFTP can run transfers without blocking the shell. A background job gets its
own connection, so you keep browsing while it works.

---

## Starting a Job in the Background

Append `&` to any transfer command:

```
ftp:/home/user> get bigfile.iso &
Started background transfer #1 (bigfile.iso)
  Use 'jobs' to monitor progress

ftp:/home/user> put archive.tar.gz &
ftp:/home/user> mget *.log &
ftp:/home/user> mput -r src/ &
```

Single-file transfers and batch transfers (`mget`, `mput`) both work this way.

---

## Moving a Running Transfer to the Background

Press **Ctrl+B** while a foreground transfer is running:

```
ftp:/home/user> get bigfile.iso
Downloading bigfile.iso [####>-------] 12.40 MiB/98.00 MiB (2 minutes)
✓ Moved to background transfer #2 (bigfile.iso, resuming from 12.40 MB)
  Use 'jobs' to monitor progress
```

GotyFTP measures how much already landed on disk and starts the background job
from there — the bytes already transferred are not fetched again. For FTP this
uses the `REST` command; for SFTP it seeks the remote handle.

Press **ESC** instead to cancel outright.

---

## Watching Jobs

`jobs` lists everything, active and finished:

```
ftp:/home/user> jobs
Transfer Jobs:
────────────────────────────────────────────────────────────────────
ID   STATUS     TYPE       FILE            SIZE      PROGRESS    SPEED
────────────────────────────────────────────────────────────────────
1    Running    Download   bigfile.iso     98.00 MB  [████░░░] 21%  3.20 MB/s
2    Completed  Upload     archive.tar.gz  12.00 MB  [██████] 100%  -
3    Running    Batch Down *.log (2/7)     41.00 MB  [██░░░░░] 28%  1.10 MB/s
────────────────────────────────────────────────────────────────────
  Summary: Active: 2 (+ 1 batch) | Total: 3 | Use 'jobs <id>' for details
```

`jobs <id>` expands one entry — paths, speed, ETA, start and end times, and for
a batch the per-file status:

```
ftp:/home/user> jobs 3
Batch Transfer #3
════════════════════════════════════════════════════════════
  Pattern: *.log
  Direction: Download
  Status: Running
  Files: 7 total
  Progress: 2 completed, 0 failed
────────────────────────────────────────────────────────────
  Files:
    ✓ app.log (12.00 MB)
    ✓ access.log (8.00 MB)
    ⋯ error.log (21.00 MB - 34%)
    ○ debug.log (18.00 MB)
```

---

## Cancelling and Cleaning Up

```
ftp:/home/user> cancel 1
Cancelled transfer #1

ftp:/home/user> clear-jobs
Cleared 4 completed transfer(s) from history (3 individual, 1 batch)
```

`cancel` accepts both single-transfer and batch IDs. A cancelled batch stops on
the file it was working on; the files already completed stay on disk.

---

## How It Works

Each background job opens its **own** connection — a second FTP control
connection, or a second SSH session. That is why:

- the interactive shell stays responsive while a 2 GB file moves;
- a cancelled foreground transfer needs a reconnect (FTP leaves the control
  connection mid-transfer) but a background one does not affect your session;
- the server must allow more than one simultaneous connection per user. If
  yours does not, background jobs will fail to start and say so.

Progress is stored in the shared task object, which the goroutine updates and
the `jobs` command reads. Cancellation is a flag the goroutine checks between
8 KiB chunks, so it stops within a chunk rather than at the end of the file.

The last 50 finished jobs are kept for `jobs`; older ones are dropped.

---

## Limitations

- Jobs do not survive `quit`. Leaving the shell abandons anything still running.
- There is no job queue or concurrency limit: ten `&` commands open ten
  connections.
- A background job never prompts. In particular, an SFTP job cannot accept an
  unknown host key — connect interactively once so the key is recorded in
  `~/.gotyftp/known_hosts`.
