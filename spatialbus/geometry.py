from __future__ import annotations

from dataclasses import dataclass
import math


@dataclass(frozen=True, slots=True)
class Vec3:
    x: float
    y: float
    z: float = 0.0

    def __add__(self, other: Vec3) -> Vec3:
        return Vec3(self.x + other.x, self.y + other.y, self.z + other.z)

    def __sub__(self, other: Vec3) -> Vec3:
        return Vec3(self.x - other.x, self.y - other.y, self.z - other.z)

    def __mul__(self, scale: float) -> Vec3:
        return Vec3(self.x * scale, self.y * scale, self.z * scale)

    def dot(self, other: Vec3) -> float:
        return self.x * other.x + self.y * other.y + self.z * other.z

    def norm(self) -> float:
        return math.sqrt(self.dot(self))

    def unit(self) -> Vec3:
        length = self.norm()
        if length < 1e-12:
            raise ValueError("cannot normalize a zero vector")
        return self * (1.0 / length)


@dataclass(frozen=True, slots=True)
class Listener:
    id: str
    position: Vec3
    yaw_deg: float = 0.0
    ear_spacing_m: float = 0.18
    head_shadow_db: float = 8.0

    def axes(self) -> tuple[Vec3, Vec3]:
        yaw = math.radians(self.yaw_deg)
        right = Vec3(math.cos(yaw), -math.sin(yaw), 0.0)
        forward = Vec3(math.sin(yaw), math.cos(yaw), 0.0)
        return right, forward

    def ear_positions(self) -> tuple[Vec3, Vec3]:
        right, _ = self.axes()
        half = 0.5 * self.ear_spacing_m
        return self.position - right * half, self.position + right * half

    def ear_axes(self) -> tuple[Vec3, Vec3]:
        right, _ = self.axes()
        return right * -1.0, right

    def with_pose(self, position: Vec3, yaw_deg: float, new_id: str) -> Listener:
        return Listener(
            id=new_id,
            position=position,
            yaw_deg=yaw_deg,
            ear_spacing_m=self.ear_spacing_m,
            head_shadow_db=self.head_shadow_db,
        )


@dataclass(frozen=True, slots=True)
class Source:
    id: str
    position: Vec3
    priority: float = 1.0
    level: float = 1.0


@dataclass(frozen=True, slots=True)
class Speaker:
    id: str
    listener_id: str
    side: str
    position: Vec3


@dataclass(frozen=True, slots=True)
class Ear:
    id: str
    listener_id: str
    side: str
    position: Vec3


@dataclass(frozen=True, slots=True)
class Scene:
    listeners: tuple[Listener, ...]
    sources: tuple[Source, ...]
    speed_of_sound_m_s: float = 343.0
    speaker_offset_m: float = 0.45
    speaker_forward_m: float = 0.08
    reference_distance_m: float = 1.0
    listener_absorption_db: float = 3.0

    def __post_init__(self) -> None:
        if not self.listeners:
            raise ValueError("scene needs at least one listener")
        if not self.sources:
            raise ValueError("scene needs at least one source")
        ids = [item.id for item in (*self.listeners, *self.sources)]
        if len(ids) != len(set(ids)):
            raise ValueError("listener and source ids must be unique")

    def speakers(self) -> tuple[Speaker, ...]:
        result: list[Speaker] = []
        for listener in self.listeners:
            right, forward = listener.axes()
            center = listener.position + forward * self.speaker_forward_m
            for side, sign in (("L", -1.0), ("R", 1.0)):
                result.append(
                    Speaker(
                        id=f"{listener.id}:{side}",
                        listener_id=listener.id,
                        side=side,
                        position=center + right * (sign * self.speaker_offset_m),
                    )
                )
        return tuple(result)

    def ears(self) -> tuple[Ear, ...]:
        result: list[Ear] = []
        for listener in self.listeners:
            left, right = listener.ear_positions()
            result.append(Ear(f"{listener.id}:L", listener.id, "L", left))
            result.append(Ear(f"{listener.id}:R", listener.id, "R", right))
        return tuple(result)

    def listener_index(self, listener_id: str) -> int:
        for index, listener in enumerate(self.listeners):
            if listener.id == listener_id:
                return index
        raise KeyError(listener_id)
