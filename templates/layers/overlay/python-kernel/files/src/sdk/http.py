"""HTTP building blocks for plugins, so that they do not depend on the kernel."""

from typing import NoReturn

from fastapi import APIRouter as Router
from fastapi import HTTPException, Request

__all__ = ["Request", "Router", "not_implemented"]


def not_implemented(operation: str) -> NoReturn:
    """Answer 501 for an operation that the model declares and nobody wrote yet."""
    raise HTTPException(501, f"{operation} is declared in model/contracts and is not implemented yet")
