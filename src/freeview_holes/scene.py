"""Small deterministic ray-cast scene used by the free-viewpoint demo."""

from __future__ import annotations

from dataclasses import dataclass

import numpy as np


@dataclass(frozen=True)
class Camera:
    name: str
    position: tuple[float, float, float]
    width: int
    height: int
    fx: float
    fy: float
    cx: float
    cy: float

    @property
    def center(self) -> np.ndarray:
        return np.asarray(self.position, dtype=np.float64)

    def rays(self) -> tuple[np.ndarray, np.ndarray]:
        yy, xx = np.mgrid[0 : self.height, 0 : self.width].astype(np.float64)
        u = (xx + 0.5 - self.cx) / self.fx
        v = (yy + 0.5 - self.cy) / self.fy
        return u, v

    def unproject(self, depth: np.ndarray) -> np.ndarray:
        u, v = self.rays()
        return np.stack(
            (
                self.center[0] + u * depth,
                self.center[1] + v * depth,
                self.center[2] + depth,
            ),
            axis=-1,
        )

    def project(self, points: np.ndarray) -> tuple[np.ndarray, np.ndarray, np.ndarray]:
        local = points - self.center
        z = local[..., 2]
        safe_z = np.where(np.abs(z) > 1e-9, z, 1e-9)
        u = self.fx * local[..., 0] / safe_z + self.cx - 0.5
        v = self.fy * local[..., 1] / safe_z + self.cy - 0.5
        return u, v, z


@dataclass
class SceneRender:
    rgb: np.ndarray
    depth: np.ndarray
    object_id: np.ndarray


@dataclass(frozen=True)
class Sphere:
    center: tuple[float, float, float]
    radius: float
    object_id: int


@dataclass(frozen=True)
class Box:
    center: tuple[float, float, float]
    half_size: tuple[float, float, float]
    object_id: int


class LayeredScene:
    """Three textured objects in front of a large, softly striped wall."""

    wall_depth = 8.0

    def __init__(self) -> None:
        self.spheres = (
            Sphere((-0.62, 0.03, 3.35), 1.28, 1),
            Sphere((0.16, 0.58, 2.20), 0.34, 3),
        )
        self.boxes = (Box((0.55, -0.12, 2.70), (0.44, 0.76, 0.52), 2),)

    @staticmethod
    def _normalize(color: np.ndarray) -> np.ndarray:
        return np.clip(color, 0.0, 1.0).astype(np.float32)

    def _wall_color(self, points: np.ndarray) -> np.ndarray:
        x, y = points[..., 0], points[..., 1]
        wave = 0.5 + 0.5 * np.sin(1.15 * x + 0.55 * np.sin(1.4 * y))
        ribbon = 0.5 + 0.5 * np.sin(2.8 * y - 0.9 * x + 1.6 * wave)
        dark = np.array([0.055, 0.30, 0.46])
        light = np.array([0.25, 0.67, 0.73])
        warm = np.array([0.11, 0.49, 0.60])
        color = dark + (light - dark) * wave[..., None]
        color = color * (0.82 + 0.18 * ribbon[..., None])
        glow = np.clip(0.35 - 0.035 * (x * x + 0.7 * y * y), 0.0, 0.35)
        return self._normalize(color + (warm - color) * glow[..., None])

    def _sphere_color(self, points: np.ndarray, sphere: Sphere) -> np.ndarray:
        center = np.asarray(sphere.center)
        normal = (points - center) / sphere.radius
        light = np.array([-0.35, -0.55, 0.76])
        diffuse = 0.45 + 0.55 * np.clip(normal @ light, 0.0, 1.0)
        bands = 0.5 + 0.5 * np.sin(10.0 * normal[..., 0] + 4.0 * normal[..., 2])
        if sphere.object_id == 1:
            low = np.array([0.64, 0.20, 0.12])
            high = np.array([0.96, 0.53, 0.25])
        else:
            low = np.array([0.72, 0.56, 0.10])
            high = np.array([0.98, 0.86, 0.34])
        color = low + (high - low) * (0.55 * bands[..., None] + 0.45 * normal[..., 2, None])
        return self._normalize(color * diffuse[..., None])

    def _box_color(self, points: np.ndarray) -> np.ndarray:
        x, y, z = points[..., 0], points[..., 1], points[..., 2]
        cell = np.floor(7.0 * x + 4.0 * y + 3.0 * z).astype(np.int32)
        checker = (cell & 1).astype(np.float64)[..., None]
        lavender = np.array([0.34, 0.24, 0.66])
        cream = np.array([0.87, 0.78, 0.93])
        stripe = 0.5 + 0.5 * np.sin(15.0 * y + 5.0 * z)
        color = lavender + (cream - lavender) * checker
        return self._normalize(color * (0.82 + 0.18 * stripe[..., None]))

    @staticmethod
    def _sphere_intersection(
        origin: np.ndarray, direction: np.ndarray, sphere: Sphere
    ) -> np.ndarray:
        center = np.asarray(sphere.center)
        offset = origin[None, None, :] - center
        a = np.sum(direction * direction, axis=-1)
        b = 2.0 * np.sum(direction * offset, axis=-1)
        c = np.sum(offset * offset, axis=-1) - sphere.radius**2
        disc = b * b - 4.0 * a * c
        root = np.sqrt(np.maximum(disc, 0.0))
        near = (-b - root) / (2.0 * a)
        return np.where(disc >= 0.0, near, np.inf)

    @staticmethod
    def _box_intersection(
        origin: np.ndarray, direction: np.ndarray, box: Box
    ) -> np.ndarray:
        center = np.asarray(box.center)
        half = np.asarray(box.half_size)
        low = center - half
        high = center + half
        with np.errstate(divide="ignore", invalid="ignore"):
            t0 = (low[None, None, :] - origin[None, None, :]) / direction
            t1 = (high[None, None, :] - origin[None, None, :]) / direction
        t_near = np.nanmax(np.minimum(t0, t1), axis=-1)
        t_far = np.nanmin(np.maximum(t0, t1), axis=-1)
        hit = (t_far >= np.maximum(t_near, 0.0)) & (t_near > 1e-6)
        return np.where(hit, t_near, np.inf)

    def render(self, camera: Camera) -> SceneRender:
        u, v = camera.rays()
        direction = np.stack((u, v, np.ones_like(u)), axis=-1)
        origin = camera.center

        depth = np.full((camera.height, camera.width), self.wall_depth, np.float64)
        object_id = np.zeros_like(depth, dtype=np.int8)
        points = origin + direction * self.wall_depth
        color = self._wall_color(points)

        for sphere in self.spheres:
            t = self._sphere_intersection(origin, direction, sphere)
            hit = t < depth
            if np.any(hit):
                depth[hit] = t[hit]
                object_id[hit] = sphere.object_id
                hit_points = origin + direction[hit] * t[hit, None]
                color[hit] = self._sphere_color(hit_points, sphere)

        for box in self.boxes:
            t = self._box_intersection(origin, direction, box)
            hit = t < depth
            if np.any(hit):
                depth[hit] = t[hit]
                object_id[hit] = box.object_id
                hit_points = origin + direction[hit] * t[hit, None]
                color[hit] = self._box_color(hit_points)

        return SceneRender(
            rgb=self._normalize(color),
            depth=depth.astype(np.float32),
            object_id=object_id,
        )


def make_cameras(width: int = 640, height: int = 400) -> tuple[Camera, ...]:
    focal = 470.0
    return tuple(
        Camera(
            name=f"cam_{index}",
            position=(x, 0.0, 0.0),
            width=width,
            height=height,
            fx=focal,
            fy=focal,
            cx=width / 2.0,
            cy=height / 2.0,
        )
        for index, x in enumerate((-0.42, 0.0, 0.42))
    )


def make_target(
    camera: Camera, x: float, width: int = 480, height: int = 320
) -> Camera:
    return Camera(
        name=f"novel_x={x:.2f}",
        position=(x, 0.0, 0.0),
        width=width,
        height=height,
        fx=camera.fx,
        fy=camera.fy,
        cx=width / 2.0,
        cy=height / 2.0,
    )
