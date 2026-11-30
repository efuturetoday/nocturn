# The satellite

A speaker in a room that you talk to. ESP32 firmware, ESP-IDF, about 4,000 lines of C over
41 tracked source files.

**One board:** the [Waveshare ESP32-S3-AUDIO-Board](https://docs.waveshare.com/ESP32-S3-AUDIO-Board).
That is the only one this is written against and the only one it has been measured on. The narrow
claim is about echo cancellation rather than pin counts: what the canceller leaves of the speaker's
own voice decides whether the board can hear a person while it is talking, and that depends on this
microphone in this enclosure at this distance from this driver. Same chip, different acoustics, is a
different measurement.

It is not a client in the usual sense. It holds no key you type, has no screen to show a pairing
code, and cannot approve anything — a hallway speaker that could authorise an action would defeat
the reason approvals leave the room in the first place. What it does is carry a microphone, a
speaker, and a ring of light that never lies about what the system is doing.

## The one contract with the daemon

There is no shared code. The whole coupling is the WebSocket protocol in `internal/serve` — tagged
JSON for control, raw binary frames for audio, which are the only frames on the socket that are not
commands. Anything that speaks it is a satellite.

Two rules make the ring honest, and both come from the same observation: **a round trip is slower
than a person's sense of immediacy.**

- **The board owns what it can see itself.** The falling edge of the voice detector, the amplifier
  actually running, playback finishing. `LISTENING → THINKING` is decided here, because the daemon
  cannot report it any sooner than the round trip the person is already waiting through.
- **The daemon owns what only it can see.** A session opening, going idle, and — the one state no
  device could infer — a tool waiting for a human decision on somebody's phone.

An `idle` that arrives while the speaker is still running is **held, not obeyed**. The model
stopping generating is not the audio stopping: seconds of it are still in the daemon's backlog, the
socket, the playout ring and the DMA. Only this board knows when the last sample is out, so only
this board ends the conversation.

Recording for voice enrolment is its own state, and while it runs the ring goes **steady red** — a
deliberate departure from the fault colour, which blinks. Somebody walking into the room should be
able to tell they are being recorded without knowing the palette.

### What the daemon sends an appliance, and when

An appliance is sent the messages of its own contract and nothing else: no chat, no list, no
notification, not the words of its own conversation (`voice.said` and `voice.tool` go only to a
device that shows a transcript). Each message is a text frame with a `type`; match on that field,
not on a word anywhere in the text. Everything about a session travels on a queue of the
connection's own, which overtakes speech and is never dropped — a device that stops taking it is
disconnected instead.

| `type` | Fields | When |
|---|---|---|
| `voice.state` | `ws`, `state` | see below |
| `voice.interrupt` | — | drop everything buffered and not yet played: the model noticed the person talking over it, or the answer to this board's `voice.barge` (it then also covers speech already in flight when the board flushed) |
| `capture.start`, `capture.stop` | — | a household member's device asks this board to record for enrolment, or to stop |
| `error` | `text` | only in answer to a command this board sent, e.g. a `voice.wake` with no live model configured |

Binary frames from the daemon are speech: 16 kHz mono PCM16 little-endian in 20 ms frames of 640
bytes, sent only against credit, whole frames only.

`voice.state` carries only what the daemon alone can see, in this order per session:

1. **`listening`** — exactly once, the answer to `voice.wake`: the session this board asked for is
   open. It is never sent again in that session, so it is the acknowledgement and nothing else.
2. any number of **`approval` → `thinking`** pairs, never nested:
   - **`approval`** when the session starts waiting on a person's decision on another device — the
     first of its asks; overlapping asks are one wait.
   - **`thinking`** when the last of them is answered, refused, timed out or withdrawn, and the model
     has the result. It ends the wait and says nothing about the speaker.
3. **`idle`** — once, last: the session is over (the model hung up, silence, the budget, `voice.end`,
   the provider closing).

The daemon never sends `speaking` and never a state meant to contradict playback: it cannot see the
speaker. What the board does with each, so the ring stays true:

- `listening`: acknowledges the wake word; LISTENING.
- `approval`: a fact that holds until `thinking` or `idle` — show APPROVAL whenever it holds and the
  speaker is not running. Arriving while SPEAKING it is held, like `idle`, and shown when playback
  ends; speech during the wait (the model telling the room about it) is SPEAKING, and APPROVAL again
  after it while the fact still holds.
- `thinking`: clears the approval. From APPROVAL go to THINKING, whose own timeout returns to
  LISTENING when nothing comes; while SPEAKING change nothing. Anywhere else it is stale.
- `idle`: held while the speaker runs, obeyed when playback ends; an `idle` before this session's
  `listening` belongs to the previous one.

What the board sends: `voice.wake`, `voice.credit` (its whole playout queue on wake, then what playback
freed, including what a flush freed), `voice.speech` (a voice heard while no reply plays),
`voice.barge` (it stopped its own speaker over a voice — handled as an interruption), `voice.end`,
and binary microphone frames, 16 kHz mono PCM16 of any length (this firmware sends 64 ms, 2048 bytes).

## Layout

```
main/state/              the event-loop state machine — start here, it is the interesting part
main/net/                wifi · provisioning · mDNS discovery · uplink · link
main/speech_det_driver/  wake word and voice activity
main/audio_out/          playout ring, credit-based flow control
main/micbuf/             the microphone buffer feeding the uplink
main/rgb_led_driver/     the ring
main/button/  main/tca9555_driver/  main/hardeware_driver/   board I/O
main/bench/              on-board timing, for the numbers in the comments
tools/ring.html          a browser simulator of the ring, to design the states against
```

Nothing is polled. Every state change arrives as an event on this module's own loop: a socket that
drops and reconnects between two samples is invisible to a poll, and would leave the ring showing a
link that briefly did not exist.

## Building and flashing

```bash
./build.sh                 # ESP-IDF in Espressif's container — the toolchain is not installed on the host
./flash.sh                 # build, flash, and open the monitor
./provision.sh             # write this board's identity and daemon address into NVS
```

The toolchain stays in a container on purpose: ESP-IDF wants its own Python virtualenv and roughly
2 GB of cross-compiler. There is a native arm64 image, so nothing is emulated.

Provisioning exists because the join flow has nothing to work with here — no screen, no keyboard.
An already-paired device asks the daemon for a token on this board's behalf, and a device may only
enrol a class whose abilities its own class already covers. An appliance therefore enrols nothing,
which is what makes a stolen speaker a dead end.

`managed_components/` is fetched by ESP-IDF on the first build and is not committed; neither is
`sdkconfig`, `build/` or `.flash/`.
