//! Porthole: a round display that shows whatever its server sends.
//!
//! The display paints the pieces of picture that arrive over Wi-Fi straight
//! onto the glass; it draws nothing of its own except the screens for
//! setting it up and for when the server can't be reached.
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
use embedded_graphics::primitives::Rectangle;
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
use helm::net::{self, Piece};
use log::{info, warn};
use mipidsi::Builder;
use mipidsi::interface::SpiInterface;
use mipidsi::models::GC9A01;
use mipidsi::options::{ColorInversion, ColorOrder};
use qrcodegen_no_heap::{QrCode, QrCodeEcc, Version};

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
    let name = format!("Wi-Fi: {}", net::HOTSPOT_NAME);
    let password = format!("Key: {}", net::HOTSPOT_PASSWORD);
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
fn unpack(piece: &Piece) -> Option<(u16, u16, u16, u16, Pixels<'_>)> {
    let bytes = piece.bytes.get(..piece.len)?;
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
    let _home_network = net::start(spawner, peripherals.WIFI, peripherals.FLASH);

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
    let _ = display.clear(DARK);
    info!("display ready");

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
            match notice {
                // The server sends the whole picture after connecting.
                Notice::None => {}
                Notice::Setup => draw_setup(&mut display),
                Notice::Joining => draw_lines(&mut display, &[("porthole", Rgb565::WHITE), ("joining Wi-Fi", DIM)]),
                Notice::Offline => draw_lines(&mut display, &[("porthole", Rgb565::WHITE), ("no connection", DIM)]),
            }
        }

        match select(net::PIECES.receive(), Timer::after(Duration::from_millis(500))).await {
            Either::First(piece) => {
                match unpack(&piece) {
                    Some((x, y, width, height, pixels)) => {
                        let _ = display.set_pixels(x, y, x + width - 1, y + height - 1, pixels);
                    }
                    None => warn!("a piece of picture made no sense"),
                }
                // Tell the server the picture is up, so it sends the next.
                if piece.len > 0 && piece.bytes[0] & LAST != 0 {
                    net::PAINTED.signal(());
                }
            }
            Either::Second(()) => {}
        }
    }
}
