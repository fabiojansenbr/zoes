use std::sync::OnceLock;

const BAYER: [u8; 64] = [
    0, 32, 8, 40, 2, 34, 10, 42, 48, 16, 56, 24, 50, 18, 58, 26, 12, 44, 4, 36, 14, 46, 6, 38, 60, 28, 52, 20, 62, 30, 54, 22, 3, 35, 11, 43, 1, 33, 9, 41, 51,
    19, 59, 27, 49, 17, 57, 25, 15, 47, 7, 39, 13, 45, 5, 37, 63, 31, 55, 23, 61, 29, 53, 21,
];

/// Fixed by the design.
const SEED: i64 = 101;
const GLINT_ODDS: f64 = 0.00035;
const GLINT_SLOT: f64 = 1.6;
const GRADS: [(f64, f64); 8] = [(1., 1.), (-1., 1.), (1., -1.), (-1., -1.), (1., 0.), (-1., 0.), (0., 1.), (0., -1.)];

#[derive(Clone, Copy, Debug, PartialEq)]
pub(crate) struct Dot {
    pub(crate) col: u16,
    pub(crate) row: u16,
    pub(crate) alpha: u8,
}

#[derive(Clone, Copy, Debug, PartialEq)]
pub(crate) struct Glint {
    pub(crate) col: u16,
    pub(crate) row: u16,
    pub(crate) lift: f32,
}

#[derive(Clone, Debug, Default, PartialEq)]
pub(crate) struct Frame {
    pub(crate) cols: u32,
    pub(crate) rows: u32,
    pub(crate) dots: Vec<Dot>,
    pub(crate) glints: Vec<Glint>,
}

pub(crate) fn cell_px(scale: f32) -> u32 {
    ((3.5 * scale).round() as u32).max(3)
}

pub(crate) fn frame(width: u32, height: u32, cell: u32, t: f64) -> Frame {
    let (cols, rows) = (width.div_ceil(cell), height.div_ceil(cell));
    let mut out = Frame { cols, rows, ..Frame::default() };
    for row in 0..rows {
        let y = f64::from(row) / f64::from(rows);
        for col in 0..cols {
            let v = field(f64::from(col) / f64::from(rows), y, t);
            let phase = t / GLINT_SLOT + hash(col.into(), row.into(), SEED);
            let slot = phase.floor() as i64;
            if hash(col.into(), row.into(), slot + SEED + 1) < GLINT_ODDS && v > 0.22 {
                out.glints.push(Glint { col: col as u16, row: row as u16, lift: (std::f64::consts::PI * phase.rem_euclid(1.)).sin() as f32 });
            } else if v > (f64::from(BAYER[(row as usize & 7) * 8 + (col as usize & 7)]) + 0.5) / 64. {
                let alpha = (255. * (0.22 + 0.7 * v).min(1.)).round() as u8;
                out.dots.push(Dot { col: col as u16, row: row as u16, alpha });
            }
        }
    }
    out
}

fn field(x: f64, y: f64, t: f64) -> f64 {
    let n = noise(x * 1.1 - t * 0.07, y * 3.6) * 0.65 + noise(x * 2.6 - t * 0.12, y * 7.5) * 0.35;
    0.06 + 0.82 * (n * 0.5 + 0.5).max(0.).powf(1.5)
}

fn perm() -> &'static [usize; 512] {
    static PERM: OnceLock<[usize; 512]> = OnceLock::new();
    PERM.get_or_init(|| {
        let mut p: [usize; 256] = std::array::from_fn(|i| i);
        let mut s: u64 = 7;
        for i in (1..256).rev() {
            s = s * 16807 % 2_147_483_647;
            p.swap(i, (s % (i as u64 + 1)) as usize);
        }
        std::array::from_fn(|i| p[i & 255])
    })
}

fn noise(x: f64, y: f64) -> f64 {
    const F: f64 = 0.366025403;
    const G: f64 = 0.211324865;
    let perm = perm();
    let s = (x + y) * F;
    let (i, j) = ((x + s).floor(), (y + s).floor());
    let t = (i + j) * G;
    let (x0, y0) = (x - i + t, y - j + t);
    let (i1, j1) = if x0 > y0 { (1, 0) } else { (0, 1) };
    let (x1, y1) = (x0 - f64::from(i1) + G, y0 - f64::from(j1) + G);
    let (x2, y2) = (x0 - 1. + 2. * G, y0 - 1. + 2. * G);
    let (ii, jj) = ((i as i64 & 255) as usize, (j as i64 & 255) as usize);
    let corner = |gx: f64, gy: f64, g: usize| {
        let a = 0.5 - gx * gx - gy * gy;
        if a < 0. {
            return 0.;
        }
        let a = a * a;
        let (vx, vy) = GRADS[g & 7];
        a * a * (vx * gx + vy * gy)
    };
    let (i1, j1) = (i1 as usize, j1 as usize);
    70. * (corner(x0, y0, perm[ii + perm[jj]]) + corner(x1, y1, perm[ii + i1 + perm[jj + j1]]) + corner(x2, y2, perm[ii + 1 + perm[jj + 1]]))
}

fn hash(a: i64, b: i64, c: i64) -> f64 {
    let h = (a * 374_761_393 + b * 668_265_263 + c * 2_147_483_647) as i32;
    let h = (h ^ (h as u32 >> 13) as i32).wrapping_mul(1_274_126_177);
    f64::from((h ^ (h as u32 >> 16) as i32) as u32) / 4_294_967_296.
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Read off the design's own `zoesDither(canvas, { variant: "current", still: true, time })` on a 640 by 800 panel at 1x.
    fn panel(t: f64) -> Frame {
        frame(640, 800, cell_px(1.), t)
    }

    fn alpha_at(f: &Frame, col: u16, row: u16) -> u8 {
        f.dots.iter().find(|d| d.col == col && d.row == row).map_or(0, |d| d.alpha)
    }

    #[test]
    fn cells_are_four_pixels_at_1x_and_seven_at_2x() {
        assert_eq!((cell_px(1.), cell_px(2.), cell_px(0.5)), (4, 7, 3));
    }

    #[test]
    fn the_panel_at_three_seconds_matches_the_design_dot_for_dot() {
        let f = panel(3.);
        assert_eq!((f.cols, f.rows), (160, 200));
        assert_eq!(f.dots.len(), 10959);
        assert_eq!(f.dots.iter().map(|d| u32::from(d.alpha)).sum::<u32>(), 1_395_553);
        for (col, row, alpha) in
            [(0, 0, 86), (1, 0, 0), (80, 100, 148), (81, 100, 0), (159, 199, 174), (40, 20, 102), (120, 150, 110), (7, 8, 0), (100, 60, 154), (33, 177, 157)]
        {
            assert_eq!(alpha_at(&f, col, row), alpha, "cell {col},{row}");
        }
    }

    #[test]
    fn glints_light_the_same_cells_as_the_design_and_never_hold_a_dot() {
        let f = panel(3.);
        let cells: Vec<_> = f.glints.iter().map(|g| (g.col, g.row)).collect();
        assert_eq!(cells, [(113, 1), (79, 29), (111, 149), (88, 163), (158, 176)]);
        assert!(f.glints.iter().all(|g| alpha_at(&f, g.col, g.row) == 0));
        let near_peak = f.glints.iter().find(|g| (g.col, g.row) == (111, 149)).expect("a glint");
        assert!((near_peak.lift - 0.9619).abs() < 1e-3);
    }

    #[test]
    fn the_stream_moves_with_time() {
        assert_ne!(panel(3.).dots, panel(4.).dots);
        assert_eq!(panel(3.), panel(3.));
    }
}
