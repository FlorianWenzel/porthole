//! Porthole: a round display that shows whatever its server sends.
//!
//! The display paints the pieces of picture that arrive over Wi-Fi straight
//! onto the glass; it draws nothing of its own except the screens for
//! setting it up and for when the server can't be reached.
//!
//! A short animation it can be given whole, to play by itself: that is as
//! smooth as the display can paint, whatever the network does.
//!
//! GC9A01, 240x240: SCL -> GPIO4, SDA -> GPIO3, DC -> GPIO2, CS -> GPIO1,
//! RST -> GPIO0, VCC -> 5V, GND -> G.
#![no_std]
#![no_main]
#![deny(
    clippy::mem_forget,
    reason = "mem::forget is generally not safe to do with esp_hal types, especially those \
    holding buffers for the duration of a data transfer."
)]
#![deny(clippy::large_stack_frames)]

extern crate alloc;

use alloc::format;

use embassy_executor::Spawner;
use embassy_futures::select::{Either, select};
use embassy_time::{Duration, Instant, Timer};
use embedded_graphics::mono_font::MonoTextStyle;
use embedded_graphics::mono_font::iso_8859_1::FONT_10X20;
use embedded_graphics::pixelcolor::Rgb565;
use embedded_graphics::pixelcolor::raw::RawU16;
use embedded_graphics::prelude::*;
use embedded_graphics::primitives::{Circle, Line, PrimitiveStyle, Rectangle};
use embedded_graphics::text::{Alignment, Text};
use embedded_hal_bus::spi::ExclusiveDevice;
use esp_backtrace as _;
use esp_hal::clock::CpuClock;
use esp_hal::delay::Delay;
use esp_hal::gpio::{Level, Output, OutputConfig};
use esp_hal::spi::Mode;
use esp_hal::spi::master::{Config as SpiConfig, Spi};
use esp_hal::time::Rate;
use esp_hal::timer::timg::TimerGroup;
use helm::net::{self, PROGRAMME_ROOM};
use log::{info, warn};
use mipidsi::Builder;
use mipidsi::interface::SpiInterface;
use mipidsi::models::GC9A01;
use mipidsi::options::{ColorInversion, ColorOrder};
use qrcodegen_no_heap::{QrCode, QrCodeEcc, Version};
use static_cell::ConstStaticCell;

esp_bootloader_esp_idf::esp_app_desc!();

const SIDE: u16 = 240;
const DARK: Rgb565 = Rgb565::new(1, 3, 2);
const DIM: Rgb565 = Rgb565::new(18, 40, 22);

/// How long the server may be out of reach before the display says so.
const PATIENCE: Duration = Duration::from_secs(20);

/// What the display shows of its own accord.
#[derive(Clone, Copy, PartialEq, Eq)]
enum Notice {
    /// Nothing: the picture is the server's.
    None,
    /// How to join the display's hotspot.
    Setup,
    Joining,
    Offline,
}

/// A few centred lines of text.
fn draw_lines(display: &mut impl DrawTarget<Color = Rgb565>, lines: &[(&str, Rgb565)]) {
    let _ = display.clear(DARK);
    let top = 120 - (lines.len() as i32 - 1) * 13 + 6;
    for (i, (line, colour)) in lines.iter().enumerate() {
        let _ = Text::with_alignment(
            line,
            Point::new(120, top + i as i32 * 26),
            MonoTextStyle::new(&FONT_10X20, *colour),
            Alignment::Center,
        )
        .draw(display);
    }
}

/// Sine and cosine of an angle in degrees, near enough for drawing.
fn sin_cos(degrees: f32) -> (f32, f32) {
    // Bhaskara's approximation of the sine, good to a part in a thousand.
    fn sine(mut d: f32) -> f32 {
        d %= 360.0;
        if d < 0.0 {
            d += 360.0;
        }
        let (d, sign) = if d > 180.0 { (d - 180.0, -1.0) } else { (d, 1.0) };
        sign * 4.0 * d * (180.0 - d) / (40500.0 - d * (180.0 - d))
    }
    (sine(degrees), sine(degrees + 90.0))
}

const GOLD: Rgb565 = Rgb565::new(28, 44, 7);
const PALE: Rgb565 = Rgb565::new(30, 55, 19);

/// The greeting at switch-on: a golden ball appears, spreads its wings and
/// beats them twice, and under it stand a few words. `PORTHOLE_WINGS` at
/// build time gives it the wings, `PORTHOLE_MOTTO` other words than its name.
async fn greet(display: &mut impl DrawTarget<Color = Rgb565>) {
    const WINGS: bool = option_env!("PORTHOLE_WINGS").is_some();
    const MOTTO: &str = match option_env!("PORTHOLE_MOTTO") {
        Some(words) => words,
        None => net::NAME,
    };
    let (cx, cy) = (120, 98);
    let black = Rgb565::BLACK;
    let _ = display.clear(black);
    // The ball grows out of nothing.
    for r in [3u32, 7, 11, 15, 19, 22] {
        let _ = Circle::with_center(Point::new(cx, cy), r * 2)
            .into_styled(PrimitiveStyle::with_fill(GOLD))
            .draw(display);
        Timer::after(Duration::from_millis(35)).await;
    }
    if WINGS {
        // Three feathers a side: how far they are spread (0..1) and how high
        // they are raised (degrees above level). Each picture first paints
        // over the feathers of the one before.
        let feathers = |spread: f32, raised: f32| {
            let mut lines = [(Point::zero(), Point::zero()); 6];
            for (i, (length, fan)) in [(74.0, 0.0), (60.0, -16.0), (44.0, -32.0)].into_iter().enumerate() {
                let (sin, cos) = sin_cos(raised + fan);
                let reach = length * spread;
                for (k, side) in [1.0f32, -1.0].into_iter().enumerate() {
                    let root = Point::new(cx + (side * 19.0) as i32, cy - 3 + i as i32 * 4);
                    let tip = Point::new(root.x + (side * cos * reach) as i32, root.y - (sin * reach) as i32);
                    lines[i * 2 + k] = (root, tip);
                }
            }
            lines
        };
        let mut before: Option<[(Point, Point); 6]> = None;
        let steps = [
            (0.15, 8.0), (0.3, 10.0), (0.45, 12.0), (0.6, 14.0), (0.75, 16.0), (0.9, 18.0), (1.0, 20.0),
            // two beats
            (1.0, 32.0), (1.0, 42.0), (1.0, 30.0), (1.0, 12.0), (1.0, -4.0), (1.0, 10.0),
            (1.0, 30.0), (1.0, 42.0), (1.0, 30.0), (1.0, 12.0), (1.0, -2.0), (1.0, 10.0), (1.0, 20.0),
        ];
        for (spread, raised) in steps {
            let now = feathers(spread, raised);
            if let Some(old) = before {
                for (root, tip) in old {
                    let _ = Line::new(root, tip).into_styled(PrimitiveStyle::with_stroke(black, 6)).draw(display);
                }
            }
            for (root, tip) in now {
                let _ = Line::new(root, tip).into_styled(PrimitiveStyle::with_stroke(PALE, 4)).draw(display);
            }
            // the feathers' roots lie under the ball
            let _ = Circle::with_center(Point::new(cx, cy), 44)
                .into_styled(PrimitiveStyle::with_fill(GOLD))
                .draw(display);
            before = Some(now);
            Timer::after(Duration::from_millis(45)).await;
        }
    }
    let _ = Text::with_alignment(MOTTO, Point::new(120, 176), MonoTextStyle::new(&FONT_10X20, PALE), Alignment::Center)
        .draw(display);
    Timer::after(Duration::from_millis(1100)).await;
}

/// The largest QR code we draw: enough for the hotspot's details.
const QR_MAX: Version = Version::new(6);
const QR_PIXELS: i32 = 124;

/// A QR code that makes a phone join the hotspot, with the same details to
/// type by hand above and below it.
fn draw_setup(display: &mut impl DrawTarget<Color = Rgb565>) {
    let join = format!("WIFI:T:WPA;S:{};P:{};;", net::HOTSPOT_NAME, net::HOTSPOT_PASSWORD);
    let mut scratch = [0u8; QR_MAX.buffer_len()];
    let mut squares = [0u8; QR_MAX.buffer_len()];
    let code = QrCode::encode_text(
        &join,
        &mut scratch,
        &mut squares,
        QrCodeEcc::Low,
        Version::MIN,
        QR_MAX,
        None,
        true,
    );
    let _ = display.clear(Rgb565::WHITE);
    if let Ok(code) = code {
        let scale = QR_PIXELS / code.size();
        let side = code.size() * scale;
        let corner = 120 - side / 2;
        let area = Rectangle::new(Point::new(corner, corner), Size::new(side as u32, side as u32));
        let colours = area.points().map(|pixel| {
            if code.get_module((pixel.x - corner) / scale, (pixel.y - corner) / scale) {
                Rgb565::BLACK
            } else {
                Rgb565::WHITE
            }
        });
        let _ = display.fill_contiguous(&area, colours);
    }
    let text = MonoTextStyle::new(&FONT_10X20, Rgb565::BLACK);
    let (wifi, key) = if net::GERMAN { ("WLAN", "PW") } else { ("Wi-Fi", "Key") };
    let name = format!("{wifi}: {}", net::HOTSPOT_NAME);
    let password = format!("{key}: {}", net::HOTSPOT_PASSWORD);
    let _ = Text::with_alignment(&name, Point::new(120, 46), text, Alignment::Center).draw(display);
    let _ = Text::with_alignment(&password, Point::new(120, 208), text, Alignment::Center).draw(display);
}

/// The pixels of a piece of picture, whichever way they were packed (see
/// server/src/wire.js). Runs out early if the piece is cut short.
struct Pixels<'a> {
    bytes: &'a [u8],
    runs: bool,
    left_in_run: u8,
    colour: u16,
}

impl Iterator for Pixels<'_> {
    type Item = Rgb565;

    fn next(&mut self) -> Option<Rgb565> {
        if !self.runs {
            let (pixel, rest) = self.bytes.split_first_chunk::<2>()?;
            self.bytes = rest;
            self.colour = u16::from_be_bytes(*pixel);
        } else {
            if self.left_in_run == 0 {
                let (run, rest) = self.bytes.split_first_chunk::<3>()?;
                self.bytes = rest;
                self.left_in_run = run[0];
                self.colour = u16::from_be_bytes([run[1], run[2]]);
                if self.left_in_run == 0 {
                    return None;
                }
            }
            self.left_in_run -= 1;
        }
        Some(Rgb565::from(RawU16::new(self.colour)))
    }
}

/// Set in a piece's first byte if it is the last of its picture.
const LAST: u8 = 0x80;

/// Where a piece goes and what it holds; None if it makes no sense.
fn unpack(bytes: &[u8]) -> Option<(u16, u16, u16, u16, Pixels<'_>)> {
    let (&[mode, x, y, width, height], pixels) = bytes.split_first_chunk::<5>()?;
    let mode = mode & !LAST;
    let (x, y, width, height) = (x as u16, y as u16, width as u16, height as u16);
    if !(1..=2).contains(&mode) || width == 0 || height == 0 || x + width > SIDE || y + height > SIDE {
        return None;
    }
    Some((
        x,
        y,
        width,
        height,
        Pixels { bytes: pixels, runs: mode == 2, left_in_run: 0, colour: 0 },
    ))
}

/// An animation the display plays by itself (see server/wire.go): its
/// steps, kept in memory, each a list of pieces to paint.
struct Programme {
    steps: u16,
    every: Duration,
    /// Start again after the last step.
    again: bool,
    /// How many bytes it has, and how many of them have arrived.
    size: usize,
    filled: usize,
    playing: bool,
    /// The step to paint next, where it starts, and when it is due.
    step: u16,
    at: usize,
    due: Instant,
}

impl Programme {
    const fn none() -> Self {
        Self {
            steps: 0,
            every: Duration::from_millis(1000),
            again: false,
            size: 0,
            filled: 0,
            playing: false,
            step: 0,
            at: 0,
            due: Instant::from_ticks(0),
        }
    }

    /// "A programme follows": steps, milliseconds per step, again, size.
    fn announced(message: &[u8]) -> Self {
        let Ok(&[_, s1, s0, m1, m0, again, z3, z2, z1, z0]) = <&[u8; 10]>::try_from(message) else {
            return Self::none();
        };
        let size = u32::from_be_bytes([z3, z2, z1, z0]) as usize;
        Self {
            steps: u16::from_be_bytes([s1, s0]),
            every: Duration::from_millis(u16::from_be_bytes([m1, m0]).max(1) as u64),
            again: again == 1,
            // One that does not fit is not kept at all.
            size: if size <= PROGRAMME_ROOM { size } else { 0 },
            ..Self::none()
        }
    }

    /// The next step's pieces, one after the other; None when the step is
    /// through (or the programme is damaged, which ends it).
    fn next_piece<'a>(&mut self, room: &'a [u8], left: &mut u16) -> Option<&'a [u8]> {
        if *left == 0 {
            return None;
        }
        let length = room.get(self.at..self.at + 2)?;
        let length = u16::from_be_bytes([length[0], length[1]]) as usize;
        let piece = room.get(self.at + 2..self.at + 2 + length)?;
        self.at += 2 + length;
        *left -= 1;
        Some(piece)
    }
}

static ROOM: ConstStaticCell<[u8; PROGRAMME_ROOM]> = ConstStaticCell::new([0; PROGRAMME_ROOM]);

#[allow(
    clippy::large_stack_frames,
    reason = "it's not unusual to allocate larger buffers etc. in main"
)]
#[esp_rtos::main]
async fn main(spawner: Spawner) -> ! {
    esp_println::logger::init_logger_from_env();

    let config = esp_hal::Config::default().with_cpu_clock(CpuClock::max());
    let peripherals = esp_hal::init(config);

    // Memory for the Wi-Fi driver and for text built at run time.
    esp_alloc::heap_allocator!(#[esp_hal::ram(reclaimed)] size: 64 * 1024);
    esp_alloc::heap_allocator!(size: 40 * 1024);

    let timg0 = TimerGroup::new(peripherals.TIMG0);
    esp_rtos::start(timg0.timer0, peripherals.FROM_CPU_INTR0);

    // Wi-Fi, the setup hotspot and the connection to the server all run
    // alongside the loop below.

    let spi = Spi::new(
        peripherals.SPI2,
        SpiConfig::default()
            .with_frequency(Rate::from_mhz(20))
            .with_mode(Mode::_0),
    )
    .unwrap()
    .with_sck(peripherals.GPIO4)
    .with_mosi(peripherals.GPIO3);
    let cs = Output::new(peripherals.GPIO1, Level::High, OutputConfig::default());
    let dc = Output::new(peripherals.GPIO2, Level::Low, OutputConfig::default());
    let rst = Output::new(peripherals.GPIO0, Level::High, OutputConfig::default());
    let mut buffer = [0u8; 512];
    let interface = SpiInterface::new(ExclusiveDevice::new_no_delay(spi, cs).unwrap(), dc, &mut buffer);
    let mut display = Builder::new(GC9A01, interface)
        .reset_pin(rst)
        .invert_colors(ColorInversion::Inverted)
        .color_order(ColorOrder::Bgr)
        .init(&mut Delay::new())
        .unwrap();
    info!("display ready");
    // A greeting, before the radio is switched on: that is the moment a
    // weak cable or charger gives way, and a display that has already shown
    // something says clearly that it is not the display's fault.
    greet(&mut display).await;

    // Wi-Fi, the setup hotspot and the connection to the server all run
    // alongside the loop below.
    let _home_network = net::start(spawner, peripherals.WIFI, peripherals.FLASH);

    let room = ROOM.take();
    let mut programme = Programme::none();
    // Paints one piece; false if it made no sense.
    macro_rules! paint {
        ($bytes:expr) => {
            match unpack($bytes) {
                Some((x, y, width, height, pixels)) => {
                    let _ = display.set_pixels(x, y, x + width - 1, y + height - 1, pixels);
                    true
                }
                None => false,
            }
        };
    }

    let mut notice = Notice::None;
    let mut reached_at: Option<Instant> = None;
    let mut lost_at = Instant::now();
    let mut was_reached = false;

    loop {
        // What should be said, if anything.
        let reached = net::server_reached();
        if reached != was_reached {
            was_reached = reached;
            if reached {
                reached_at = Some(Instant::now());
            } else {
                lost_at = Instant::now();
            }
        }
        let wanted = if reached {
            Notice::None
        } else if net::setup_mode() {
            Notice::Setup
        } else if reached_at.is_none() {
            Notice::Joining
        } else if lost_at.elapsed() > PATIENCE {
            Notice::Offline
        } else {
            // A short gap: leave the last picture up.
            notice
        };
        if wanted != notice {
            notice = wanted;
            if notice != Notice::None {
                programme.playing = false;
            }
            match notice {
                // The server sends the whole picture after connecting.
                Notice::None => {}
                Notice::Setup => draw_setup(&mut display),
                Notice::Joining => {
                    let what = if net::GERMAN { "verbinde mit WLAN" } else { "joining Wi-Fi" };
                    draw_lines(&mut display, &[(net::NAME, Rgb565::WHITE), (what, DIM)]);
                }
                Notice::Offline => {
                    let what = if net::GERMAN { "keine Verbindung" } else { "no connection" };
                    draw_lines(&mut display, &[(net::NAME, Rgb565::WHITE), (what, DIM)]);
                }
            }
        }

        let wake = if programme.playing {
            Timer::at(programme.due)
        } else {
            Timer::after(Duration::from_millis(500))
        };
        match select(net::PIECES.receive(), wake).await {
            Either::First(message) => {
                let bytes = &message.bytes[..message.len];
                match bytes.first().map(|kind| kind & !LAST) {
                    // A piece of picture. Whatever was playing is over.
                    Some(1 | 2) => {
                        programme.playing = false;
                        if !paint!(bytes) {
                            warn!("a piece of picture made no sense");
                        }
                    }
                    Some(3) => programme = Programme::announced(bytes),
                    // The next bytes of the programme.
                    Some(4) => {
                        let more = &bytes[1..];
                        let end = programme.filled + more.len();
                        if programme.size > 0 && end <= programme.size {
                            room[programme.filled..end].copy_from_slice(more);
                            programme.filled = end;
                        } else {
                            programme.size = 0;
                        }
                    }
                    // Play it.
                    Some(5) => {
                        let whole = programme.size > 0 && programme.filled == programme.size;
                        if whole && programme.steps > 0 {
                            programme.playing = true;
                            programme.step = 0;
                            programme.at = 0;
                            programme.due = Instant::now() + programme.every;
                            info!("playing {} steps of {} bytes", programme.steps, programme.size);
                        } else {
                            warn!("an animation arrived incomplete");
                        }
                    }
                    _ => warn!("a message made no sense"),
                }
                // Tell the server the picture is up, so it sends the next.
                if bytes.first().is_some_and(|kind| kind & LAST != 0) {
                    net::PAINTED.signal(());
                }
            }
            Either::Second(()) if programme.playing => {
                // One step: its number of pieces, then the pieces.
                let steps = &room[..programme.size];
                let mut left = match steps.get(programme.at..programme.at + 2) {
                    Some(count) => u16::from_be_bytes([count[0], count[1]]),
                    None => {
                        programme.playing = false;
                        continue;
                    }
                };
                programme.at += 2;
                let mut sound = true;
                while let Some(piece) = programme.next_piece(steps, &mut left) {
                    sound &= paint!(piece);
                }
                programme.step += 1;
                if left != 0 || !sound {
                    warn!("the animation is damaged");
                    programme.playing = false;
                } else if programme.step == programme.steps {
                    programme.step = 0;
                    programme.at = 0;
                    programme.playing = programme.again;
                }
                // Keep time; if painting took too long, do not try to catch up.
                programme.due += programme.every;
                if programme.due < Instant::now() {
                    programme.due = Instant::now() + programme.every;
                }
            }
            Either::Second(()) => {}
        }
    }
}
