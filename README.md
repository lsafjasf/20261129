# 20261129

Repository initialized for 20261129.

## headtrack

Timestamp-driven smoothing for head-tracked audio over jittery networks.
Go standard library only.

The receiver-side `Smoother` turns a bursty stream of timestamped head
poses into a continuous orientation for the audio renderer:

- **Timestamp-driven playout** — a cursor on the *source* timeline is
  advanced by the local render clock with only small rate corrections
  (±25%), so network jitter never whips the sound image back and forth.
- **Bounded extrapolation** — when the stream stalls, the output coasts
  on the last real velocity for at most `MaxExtrapolation`, then holds.
- **Real turns vs. repeated poses** — velocity is estimated only from
  *distinct* poses; retransmissions and re-sent unchanged frames read as
  a still head, while a genuine fast turn switches to a fast time
  constant so tracking stays tight.
- **No teleporting after recovery** — the rendered pose only ever moves
  by integration under a slew limit (`MaxTrackRate`), so a post-stall
  burst is caught up to quickly but never instantly.

```go
s := headtrack.NewSmoother(headtrack.DefaultConfig())

// network goroutine, per incoming packet:
s.Add(srcTimestamp, headtrack.Pose{Yaw: yaw, Pitch: pitch, Roll: roll})

// audio callback / render loop:
pose := s.PoseAt(time.Now())
```

Run the jitter simulation (naive vs. smoothed renderer):

```sh
go run ./cmd/headtrack-demo
go test ./...
```
