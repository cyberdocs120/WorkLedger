"""WorkLedger ML service entry point."""

from fastapi import FastAPI
from fastapi.middleware.cors import CORSMiddleware
from .routers.score import router as score_router

app = FastAPI(
    title="WorkLedger ML Service",
    description=(
        "Fraud scoring and wage anomaly detection for the WorkLedger "
        "migrant labour contract registry. Called internally by the Go API."
    ),
    version="0.1.0",
    docs_url="/docs",
)

app.add_middleware(
    CORSMiddleware,
    allow_origins=["http://localhost:8080"],  # Go API only
    allow_methods=["GET", "POST"],
    allow_headers=["Content-Type"],
)

app.include_router(score_router)


@app.get("/health")
async def health() -> dict:
    return {"status": "ok", "service": "workledger-ml"}
