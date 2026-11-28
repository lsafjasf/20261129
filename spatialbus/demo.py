from __future__ import annotations

from .dsp import bin_frequency_hz, probe_bin_indices
from .geometry import Listener, Scene, Source, Vec3


def two_listener_scene() -> Scene:
    """Two adjacent listeners sharing one four-object audio bus."""
    return Scene(
        listeners=(
            Listener("alice", Vec3(-0.60, 0.0), yaw_deg=0.0),
            Listener("bob", Vec3(0.65, 0.0), yaw_deg=0.0),
        ),
        sources=(
            Source("voice_a", Vec3(-1.8, 1.5), priority=1.2),
            Source("voice_b", Vec3(1.8, 1.2), priority=1.1),
            Source("music", Vec3(0.0, 1.2), priority=1.0),
            Source("ambience", Vec3(0.0, -1.2), priority=0.8),
        ),
        speaker_offset_m=0.45,
        listener_absorption_db=3.0,
    )


def default_probe_grid(
    sample_rate_hz: int = 48_000,
    fft_size: int = 1024,
    probe_count: int = 48,
) -> tuple[tuple[int, ...], tuple[float, ...]]:
    indices = probe_bin_indices(sample_rate_hz, fft_size, probe_count)
    frequencies = tuple(bin_frequency_hz(index, sample_rate_hz, fft_size) for index in indices)
    return indices, frequencies
