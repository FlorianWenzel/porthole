// What is on the display right now, and the displays that are connected.
//
// Whoever wants to show something hands in a card. With nothing to show, or
// when a card's time is up, the display goes back to being a clock.

import { svgFor } from "./cards.js";
import { render } from "./render.js";
import { update } from "./wire.js";

export class Screen {
  constructor({ timezone = "Europe/Berlin", now = () => Date.now() } = {}) {
    this.timezone = timezone;
    this.now = now;
    this.displays = new Set();
    this.card = null; // null: the clock
    this.shownAt = 0;
    this.expires = null;
    this.minute = null;
    this.frame = null;
    this.redraw();
  }

  // Shows a card. Throws if it is not a valid one; the display then stays
  // as it was.
  show(card) {
    const { ttl_seconds: ttl, ...rest } = card;
    const frame = render(svgFor(rest));
    clearTimeout(this.expires);
    this.expires = null;
    if (ttl !== undefined && ttl !== null) {
      if (typeof ttl !== "number" || !(ttl > 0) || ttl > 86_400) throw new Error("ttl_seconds must be between 1 and 86400");
      this.expires = setTimeout(() => this.clear(), ttl * 1000);
      this.expires.unref?.();
    }
    this.card = rest;
    this.shownAt = this.now();
    this.put(frame);
  }

  // Back to the clock.
  clear() {
    clearTimeout(this.expires);
    this.expires = null;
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
    clearTimeout(this.expires);
    clearTimeout(this.minute);
  }

  put(frame) {
    this.frame = frame;
    for (const display of this.displays) this.bring(display);
  }

  // A display has connected. `send(message, done)` sends one binary message
  // and calls `done` when it has left.
  connect(send) {
    const display = { send, shown: null, sending: false, stale: false };
    this.displays.add(display);
    this.bring(display);
    return () => this.displays.delete(display);
  }

  // Brings a display up to date. While one picture is still on its way, a
  // newer one waits, and only the newest is sent.
  bring(display) {
    if (display.sending) {
      display.stale = true;
      return;
    }
    const messages = update(display.shown, this.frame.pixels);
    display.shown = this.frame.pixels;
    if (messages.length === 0) return;
    display.sending = true;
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
    return {
      showing: this.card ? this.card.kind : "clock",
      card: this.card && this.card.kind !== "svg" ? this.card : undefined,
      since: new Date(this.shownAt).toISOString(),
      displays_connected: this.displays.size,
    };
  }
}
