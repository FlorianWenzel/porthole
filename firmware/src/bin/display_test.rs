//! Wiring check for the helm's display: a test picture that shows whether
//! the colours are right and which way up the display sits in the hub.
//!
//! GC9A01, 240x240: SCL -> GPIO4, SDA -> GPIO3, DC -> GPIO2, CS -> GPIO1,
//! RST -> GPIO0, VCC -> 5V, GND -> G.
#![no_std]
#![no_main]

use embedded_graphics::mono_font::MonoTextStyle;
use embedded_graphics::mono_font::iso_8859_1::FONT_10X20;
use embedded_graphics::pixelcolor::Rgb565;
use embedded_graphics::prelude::*;
use embedded_graphics::primitives::{Circle, PrimitiveStyle, Rectangle, Triangle};
use embedded_graphics::text::{Alignment, Text};
use embedded_hal_bus::spi::ExclusiveDevice;
use esp_backtrace as _;
use esp_hal::delay::Delay;
use esp_hal::gpio::{Level, Output, OutputConfig};
use esp_hal::main;
use esp_hal::spi::Mode;
use esp_hal::spi::master::{Config as SpiConfig, Spi};
use esp_hal::time::Rate;
use esp_println::println;
use mipidsi::Builder;
use mipidsi::interface::SpiInterface;
use mipidsi::models::GC9A01;
use mipidsi::options::{ColorInversion, ColorOrder};

esp_bootloader_esp_idf::esp_app_desc!();

#[main]
fn main() -> ! {
    let peripherals = esp_hal::init(esp_hal::Config::default());
    let delay = Delay::new();

    let spi = Spi::new(
        peripherals.SPI2,
        SpiConfig::default()
            .with_frequency(Rate::from_mhz(8))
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
    println!("display ready");

    // Four coloured quarters: red top left, green top right, blue bottom
    // left, yellow bottom right.
    let quarters = [
        (0, 0, Rgb565::RED),
        (120, 0, Rgb565::GREEN),
        (0, 120, Rgb565::BLUE),
        (120, 120, Rgb565::YELLOW),
    ];
    for (x, y, colour) in quarters {
        let _ = Rectangle::new(Point::new(x, y), Size::new(120, 120))
            .into_styled(PrimitiveStyle::with_fill(colour))
            .draw(&mut display);
    }
    // A black disc in the middle with an arrow pointing up.
    let _ = Circle::with_center(Point::new(120, 120), 150)
        .into_styled(PrimitiveStyle::with_fill(Rgb565::BLACK))
        .draw(&mut display);
    let _ = Triangle::new(Point::new(120, 55), Point::new(100, 90), Point::new(140, 90))
        .into_styled(PrimitiveStyle::with_fill(Rgb565::WHITE))
        .draw(&mut display);
    let text = MonoTextStyle::new(&FONT_10X20, Rgb565::WHITE);
    let _ = Text::with_alignment("UP", Point::new(120, 115), text, Alignment::Center).draw(&mut display);
    let _ = Text::with_alignment("kube-helm", Point::new(120, 145), text, Alignment::Center).draw(&mut display);
    println!("test picture drawn");

    // A white dot that blinks, to show the program is alive.
    let mut on = false;
    loop {
        on = !on;
        let colour = if on { Rgb565::WHITE } else { Rgb565::BLACK };
        let _ = Circle::with_center(Point::new(120, 170), 12)
            .into_styled(PrimitiveStyle::with_fill(colour))
            .draw(&mut display);
        delay.delay_millis(500);
    }
}
