// A pretend display: connects like the real one and reports what arrives.
// Usage: node test/fake-display.mjs wss://porthole.example.com <device key> [seconds]
import WebSocket from "ws";
import { paint } from "../src/wire.js";
import { SIZE } from "../src/cards.js";

const [base = "ws://127.0.0.1:8080", key = "k", seconds = "5"] = process.argv.slice(2);
const glass = new Uint16Array(SIZE * SIZE);
const display = new WebSocket(`${base}/device?key=${encodeURIComponent(key)}`);
let messages = 0;
let bytes = 0;
display.on("open", () => display.send("hello 1"));
display.on("message", (data, binary) => {
  if (!binary) return;
  messages++;
  bytes += data.length;
  paint(glass, data);
});
display.on("error", (error) => {
  console.log("turned away:", error.message);
  process.exit(1);
});
setTimeout(() => {
  console.log(`${messages} messages, ${bytes} bytes, ${glass.filter(Boolean).length} pixels lit`);
  display.close();
}, Number(seconds) * 1000);
