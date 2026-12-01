"""The engine's exceptions."""
from __future__ import annotations


class EngineError(Exception):
    """A generic engine error."""


class UnknownOperationError(EngineError):
    def __init__(self, op_type: str):
        self.op_type = op_type
        super().__init__(f"Unknown operation: '{op_type}'")


class SourceNotFoundError(EngineError):
    """An input parquet no longer exists on the storage (a removed blob or a stale key in a
    saved flow). To be turned into a 404, not a 500."""

    def __init__(self, bucket: str, key: str):
        self.bucket = bucket
        self.key = key
        self._said = (
            f"Source not found: {bucket}/{key} does not exist (the data may "
            f"have been removed). Upload the file again or refresh the source."
        )
        super().__init__(self._said)
        # what a task's result backend rebuilds the exception from (`cls(*args)`): the
        # arguments, not the sentence, or the run would show the class's name around it
        self.args = (bucket, key)

    def __str__(self) -> str:
        return self._said


class OperationError(EngineError):
    """An error while applying one of the flow's operations. `index` counts from 0, as the
    chain does; the message counts from 1, as a person does («operation #2» was the third)."""

    def __init__(self, op_type: str, index: int, message: str):
        self.op_type = op_type
        self.index = index
        super().__init__(f"Error in step {index + 1} of the chain ('{op_type}'): {message}")
