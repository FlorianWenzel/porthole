// What is on the display right now, and the displays that are connected.
//
// Whoever wants to show something hands in a card. With nothing to show, or
// when a card's time is up, the display goes back to being a clock.
//
// Some cards move: a countdown, a few frames in a loop, the dots of a
// "working" status. The display knows nothing of that; the server draws the
// next picture when it is due and sends what changed.

import { svgFor } from "./cards.js";
import { render } from "./render.js";
import { update } from "./wire.js";

const MAX_FRAMES = 120;
/// After a countdown ends, "Time's up" blinks this long.
const TIMEUP_SECONDS = 60;

export class Screen {
  constructor({ timezone = "Europe/Berlin", now = () => Date.now() } = {}) {
    this.timezone = timezone;
    this.now = now;
    this.displays = new Set();
    this.card = null; // null: the clock
    this.shownAt = 0;
    this.expires = null;
    this.minute = null;
    this.motion = null; // { every: ms, draw(now): frame or null when over }
    this.ticker = null;
    this.frame = null;
    this.redraw();
  }

  // Shows a card. Throws if it is not a valid one; the display then stays
  // as it was.
  show(card) {
    if (!card || typeof card !== "object") throw new Error("a card must be an object");
    const { ttl_seconds: ttl, ...rest } = card;
    if (ttl !== undefined && ttl !== null && (typeof ttl !== "number" || !(ttl > 0) || ttl > 86_400)) {
      throw new Error("ttl_seconds must be between 1 and 86400");
    }
    const motion = this.motionFor(rest);
    const first = motion ? motion.draw(this.now()) : render(svgFor(rest));

    this.still();
    if (ttl) {
      this.expires = setTimeout(() => this.clear(), ttl * 1000);
      this.expires.unref?.();
    }
    this.card = rest;
    this.shownAt = this.now();
    this.put(first);
    if (motion) {
      this.motion = motion;
      this.ticker = setInterval(() => this.tick(), motion.every);
      this.ticker.unref?.();
    }
  }

  // How a card moves, if it does. Everything that can be wrong with the
  // card is found here, before anything on the display changes.
  motionFor(card) {
    if (card.kind === "timer") {
      const total = card.seconds;
      if (typeof total !== "number" || !(total >= 1) || total > 86_400) throw new Error("seconds must be between 1 and 86400");
      const ends = this.now() + total * 1000;
      this.drawnKey = null;
      return {
        every: 250,
        draw: (now) => {
          const left = (ends - now) / 1000;
          if (left > 0) return this.once(`timer ${Math.ceil(left)}`, { kind: "timer", left, of: total, label: card.label, color: card.color });
          if (left < -TIMEUP_SECONDS) return null;
          const step = Math.floor(-left * 2);
          return this.once(`timeup ${step % 2}`, { kind: "timeup", label: card.label, step });
        },
      };
    }
    if (card.kind === "animation") {
      const { frames, fps = 4, loop = true } = card;
      if (!Array.isArray(frames) || frames.length < 2) throw new Error("frames must be a list of at least two SVG documents");
      if (frames.length > MAX_FRAMES) throw new Error(`at most ${MAX_FRAMES} frames`);
      if (typeof fps !== "number" || fps < 0.2 || fps > 30) throw new Error("fps must be between 0.2 and 30");
      if (frames.reduce((sum, frame) => sum + String(frame).length, 0) > 2_000_000) throw new Error("the frames are too large together (2 MB at most)");
      // Drawn once, here; a bad frame is reported with its number.
      const drawn = frames.map((svg, i) => {
        try {
          return render(svgFor({ kind: "svg", svg }));
        } catch (error) {
          throw new Error(`frame ${i + 1}: ${error.message}`);
        }
      });
      const started = this.now();
      return {
        every: Math.round(1000 / fps),
        draw: (now) => {
          const step = Math.floor(((now - started) / 1000) * fps + 0.001);
          return drawn[loop ? step % drawn.length : Math.min(step, drawn.length - 1)];
        },
      };
    }
    if (card.kind === "status" && (card.state ?? "working") === "working") {
      const drawn = [0, 1, 2].map((step) => render(svgFor({ ...card, step })));
      const started = this.now();
      return { every: 500, draw: (now) => drawn[Math.floor((now - started) / 500) % 3] };
    }
    return null;
  }

  // Draws a card, unless it is the one drawn last (a countdown is asked
  // several times a second, but changes once).
  once(key, card) {
    if (this.drawnKey !== key) {
      this.drawnKey = key;
      this.drawn = render(svgFor(card));
    }
    return this.drawn;
  }

  // The next picture of a card that moves.
  tick() {
    if (!this.motion) return;
    const frame = this.motion.draw(this.now());
    if (!frame) return this.clear();
    if (frame !== this.frame) this.put(frame);
  }

  // Stops whatever moves or is due to end.
  still() {
    clearTimeout(this.expires);
    clearInterval(this.ticker);
    this.expires = null;
    this.ticker = null;
    this.motion = null;
  }

  // Back to the clock.
  clear() {
    this.still();
    this.card = null;
    this.shownAt = this.now();
    this.redraw();
  }

  redraw() {
    if (this.card) return;
    this.put(render(svgFor({ kind: "clock", now: this.now(), timezone: this.timezone })));
  }

  // Keeps the clock going; call once on start.
  startClock() {
    const tick = () => {
      this.redraw();
      this.minute = setTimeout(tick, 60_000 - (this.now() % 60_000) + 50);
      this.minute.unref?.();
    };
    tick();
  }

  stop() {
    this.still();
    clearTimeout(this.minute);
  }

  put(frame) {
    this.frame = frame;
    for (const display of this.displays) this.bring(display);
  }

  // A display has connected. `send(message, done)` sends one binary message
  // and calls `done` when it has left.
  connect(send) {
    const display = { send, shown: null, sending: false, stale: false, sent: 0, skipped: 0 };
    this.displays.add(display);
    this.bring(display);
    return () => this.displays.delete(display);
  }

  // Brings a display up to date. While one picture is still on its way, a
  // newer one waits, and only the newest is sent: a display that cannot
  // keep up with an animation skips frames instead of falling behind.
  bring(display) {
    if (display.sending) {
      if (display.stale) display.skipped++;
      display.stale = true;
      return;
    }
    const messages = update(display.shown, this.frame.pixels);
    display.shown = this.frame.pixels;
    if (messages.length === 0) return;
    display.sending = true;
    display.sent++;
    let left = messages.length;
    for (const message of messages) {
      display.send(message, () => {
        if (--left > 0) return;
        display.sending = false;
        if (display.stale && this.displays.has(display)) {
          display.stale = false;
          this.bring(display);
        }
      });
    }
  }

  // What to tell someone who asks what the display shows.
  describe() {
    const { svg, frames, ...plain } = this.card ?? {};
    return {
      showing: this.card ? this.card.kind : "clock",
      card: this.card ? { ...plain, ...(frames ? { frames: frames.length } : {}) } : undefined,
      since: new Date(this.shownAt).toISOString(),
      displays_connected: this.displays.size,
      displays: [...this.displays].map(({ sent, skipped }) => ({ pictures_sent: sent, pictures_skipped: skipped })),
    };
  }
}
