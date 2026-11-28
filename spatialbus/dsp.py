from __future__ import annotations

import math
from collections.abc import Callable, Sequence


def _is_power_of_two(value: int) -> bool:
    return value > 0 and value & (value - 1) == 0


def fft(values: Sequence[complex], *, inverse: bool = False) -> list[complex]:
    """Radix-2 FFT with no third-party dependency."""
    size = len(values)
    if not _is_power_of_two(size):
        raise ValueError("FFT length must be a power of two")
    data = [complex(value) for value in values]

    j = 0
    for i in range(1, size):
        bit = size >> 1
        while j & bit:
            j ^= bit
            bit >>= 1
        j ^= bit
        if i < j:
            data[i], data[j] = data[j], data[i]

    length = 2
    sign = 1.0 if inverse else -1.0
    while length <= size:
        angle = sign * 2.0 * math.pi / length
        half = length // 2
        twiddle_step = complex(math.cos(angle), math.sin(angle))
        for start in range(0, size, length):
            twiddle = 1.0 + 0.0j
            for offset in range(half):
                even = data[start + offset]
                odd = data[start + offset + half] * twiddle
                data[start + offset] = even + odd
                data[start + offset + half] = even - odd
                twiddle *= twiddle_step
        length *= 2

    if inverse:
        return [value / size for value in data]
    return data


def probe_bin_indices(
    sample_rate_hz: int,
    fft_size: int,
    count: int,
    min_hz: float = 100.0,
    max_hz: float | None = None,
) -> tuple[int, ...]:
    """Select unique positive FFT bins on a log-spaced probe grid."""
    nyquist = sample_rate_hz / 2.0
    high = min(max_hz or 0.9 * nyquist, 0.9 * nyquist)
    if count < 2 or min_hz <= 0 or high <= min_hz:
        raise ValueError("invalid probe frequency range")
    ratio = high / min_hz
    indices = {
        round((min_hz * ratio ** (index / (count - 1)) / sample_rate_hz) * fft_size)
        for index in range(count)
    }
    indices = {max(1, min(fft_size // 2, index)) for index in indices}
    return tuple(sorted(indices))


def bin_frequency_hz(index: int, sample_rate_hz: int, fft_size: int) -> float:
    return index * sample_rate_hz / fft_size


def signed_bin_frequency_hz(index: int, sample_rate_hz: int, fft_size: int) -> float:
    if index <= fft_size // 2:
        return bin_frequency_hz(index, sample_rate_hz, fft_size)
    return (index - fft_size) * sample_rate_hz / fft_size


def truncated_fir_probe(
    sampler: Callable[[float], complex],
    *,
    sample_rate_hz: int,
    fft_size: int,
    taps: int,
    probe_indices: Sequence[int],
) -> tuple[complex, ...]:
    """Sample an analytic response, truncate its causal FIR, and return probes.

    The input sampler is evaluated on both positive and negative FFT bins so the
    synthesized impulse response is real. Truncation keeps the first ``taps``
    samples after the common causal delay baked into the response model.
    """
    if taps <= 0 or taps > fft_size:
        raise ValueError("taps must be in [1, fft_size]")
    spectrum = [
        sampler(signed_bin_frequency_hz(index, sample_rate_hz, fft_size))
        for index in range(fft_size)
    ]
    impulse = fft(spectrum, inverse=True)
    truncated = [value.real for value in impulse[:taps]]
    truncated.extend([0.0] * (fft_size - taps))
    truncated_spectrum = fft(truncated)
    return tuple(truncated_spectrum[index] for index in probe_indices)


def circular_mean_deg(angles_deg: Sequence[float]) -> float:
    x = sum(math.cos(math.radians(angle)) for angle in angles_deg)
    y = sum(math.sin(math.radians(angle)) for angle in angles_deg)
    return math.degrees(math.atan2(y, x))
