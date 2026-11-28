"""Image and coverage metrics for the three hole policies."""

from __future__ import annotations

import math

import numpy as np
from scipy.ndimage import binary_dilation, gaussian_filter

from .strategies import StrategyResult


def _psnr(mse: float) -> float:
    if mse <= 1e-12:
        return math.inf
    return float(-10.0 * math.log10(mse))


def ssim_map(image_a: np.ndarray, image_b: np.ndarray) -> np.ndarray:
    weights = np.array([0.299, 0.587, 0.114], dtype=np.float32)
    a = image_a @ weights
    b = image_b @ weights
    sigma = 1.5
    mu_a = gaussian_filter(a, sigma)
    mu_b = gaussian_filter(b, sigma)
    var_a = gaussian_filter(a * a, sigma) - mu_a * mu_a
    var_b = gaussian_filter(b * b, sigma) - mu_b * mu_b
    cov = gaussian_filter(a * b, sigma) - mu_a * mu_b
    c1, c2 = 0.01**2, 0.03**2
    numerator = (2.0 * mu_a * mu_b + c1) * (2.0 * cov + c2)
    denominator = (mu_a * mu_a + mu_b * mu_b + c1) * (var_a + var_b + c2)
    return numerator / np.maximum(denominator, 1e-12)


def seam_error(
    rgb: np.ndarray, filled: np.ndarray, reference_rgb: np.ndarray
) -> float | None:
    """Excess RGB jump across the hole border relative to ground truth."""
    if not np.any(filled):
        return None
    differences = []
    for axis in (0, 1):
        left = np.take(rgb, range(rgb.shape[axis] - 1), axis=axis)
        right = np.take(rgb, range(1, rgb.shape[axis]), axis=axis)
        valid_left = np.take(filled, range(filled.shape[axis] - 1), axis=axis)
        valid_right = np.take(filled, range(1, filled.shape[axis]), axis=axis)
        cross = np.logical_xor(valid_left, valid_right)
        ref_left = np.take(reference_rgb, range(reference_rgb.shape[axis] - 1), axis=axis)
        ref_right = np.take(reference_rgb, range(1, reference_rgb.shape[axis]), axis=axis)
        observed_jump = np.abs(left - right).mean(axis=-1)[cross]
        reference_jump = np.abs(ref_left - ref_right).mean(axis=-1)[cross]
        differences.append(np.abs(observed_jump - reference_jump))
    if not differences:
        return None
    joined = np.concatenate(differences, axis=0)
    return float(joined.mean()) if joined.size else None


def evaluate_strategy(
    result: StrategyResult,
    ground_truth_rgb: np.ndarray,
    hole_mask: np.ndarray,
) -> dict[str, float | None]:
    evaluated = hole_mask & result.valid
    hole_pixels = int(hole_mask.sum())
    valid_hole_pixels = int(evaluated.sum())
    hole_coverage = float(valid_hole_pixels / hole_pixels) if hole_pixels else 1.0
    if valid_hole_pixels and hole_coverage >= 0.5:
        difference = result.rgb[evaluated] - ground_truth_rgb[evaluated]
        mae = float(np.abs(difference).mean())
        mse = float(np.square(difference).mean())
        psnr = _psnr(mse)
        ssim = float(ssim_map(result.rgb, ground_truth_rgb)[evaluated].mean())
    else:
        mae = mse = psnr = ssim = None

    frame_valid = result.valid
    if np.any(frame_valid):
        full_mae = float(
            np.abs(result.rgb[frame_valid] - ground_truth_rgb[frame_valid]).mean()
        )
    else:
        full_mae = None

    return {
        "hole_mae": mae,
        "hole_rmse": math.sqrt(mse) if mse is not None else None,
        "hole_psnr": psnr,
        "hole_ssim": ssim,
        "hole_coverage": hole_coverage,
        "evaluated_hole_pixels": valid_hole_pixels,
        "frame_coverage": float(frame_valid.mean()),
        "valid_frame_mae": full_mae,
        "seam_error": seam_error(
            result.rgb, hole_mask & result.valid, ground_truth_rgb
        ),
    }


def boundary_band(mask: np.ndarray, width: int = 3) -> np.ndarray:
    grown = binary_dilation(mask, iterations=width)
    return grown & ~mask
