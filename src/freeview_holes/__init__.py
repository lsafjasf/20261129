"""Depth-aware free-viewpoint hole analysis."""

__all__ = ["PipelineConfig", "run_pipeline"]


def __getattr__(name: str):
    if name in __all__:
        from .pipeline import PipelineConfig, run_pipeline

        return {"PipelineConfig": PipelineConfig, "run_pipeline": run_pipeline}[name]
    raise AttributeError(name)
