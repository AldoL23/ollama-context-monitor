"""
Context Monitor Filter Function para OpenWebUI

Envía métricas de uso de contexto al Ollama Context Monitor para
visualizar el uso del contexto en tiempo real.

Configuración requerida en OpenWebUI:
   1. Settings > Connections > Ollama API URL:
      http://host.docker.internal:9090
      (este es el PROXY del monitor, no Ollama directo)
   2. Admin Panel > Functions > Create Function
      Nombre: "Context Monitor"
      Pegar este código → Save
   3. Activar el filtro en el chat deseado.

Requisitos:
   pip install tiktoken httpx
"""

import re
import time
import logging
from typing import Optional

import httpx
import tiktoken

log = logging.getLogger(__name__)

# Default tokenizer encoding
ENCODING = tiktoken.get_encoding("cl100k_base")

REASONING_RE = re.compile(
    r"<(think|thought|reasoning)[^>]*>.*?</\1>",
    re.IGNORECASE | re.DOTALL,
)
REASONING_START_RE = re.compile(
    r"<(think|thought|reasoning)[^>]*>.*",
    re.IGNORECASE | re.DOTALL,
)


def count_tokens(text: str) -> int:
    """Count tokens using tiktoken cl100k_base (GPT-4 compatible)."""
    if not text:
        return 0
    return len(ENCODING.encode(text))


def count_content_tokens(content) -> int:
    """Count tokens for a message content (string or OpenAI-style list)."""
    if isinstance(content, list):
        total = 0
        for part in content:
            if isinstance(part, dict) and part.get("type") == "text":
                total += count_tokens(part.get("text", ""))
            elif isinstance(part, dict) and "text" in part:
                total += count_tokens(part["text"])
        return total
    if isinstance(content, str):
        return count_tokens(content)
    return count_tokens(str(content))


def extract_reasoning(text: str) -> str:
    """Extract reasoning blocks from assistant output."""
    matches = [m.group(0) for m in REASONING_RE.finditer(text)]
    if matches:
        return "\n".join(matches)

    # Fallback: unclosed reasoning block.
    match = REASONING_START_RE.search(text)
    if match:
        return match.group(0)
    return ""


def strip_reasoning(text: str) -> str:
    """Return assistant output with reasoning blocks removed."""
    return REASONING_RE.sub("", text).strip()


class Filter:
    class Valves:
        # URL del dashboard del monitor (donde escucha /metrics)
        MONITOR_URL: str = "http://host.docker.internal:9091"
        ENABLED: bool = True

    def __init__(self):
        self.valves = self.Valves()

    async def _send_async(self, payload: dict) -> None:
        if not self.valves.ENABLED:
            return
        try:
            async with httpx.AsyncClient() as client:
                await client.post(
                    f"{self.valves.MONITOR_URL}/metrics",
                    json=payload,
                    timeout=3,
                )
        except Exception as e:
            log.warning(f"Context Monitor: no se pudo enviar métricas: {e}")

    def inlet(self, body: dict, __user__: Optional[dict] = None) -> dict:
        """Intercept request before it goes to the LLM.

        No enviamos métricas aquí para evitar registros parciales con
        response_tokens=0. El conteo completo del turno se envía en outlet().
        """
        return body

    async def outlet(self, body: dict, __user__: Optional[dict] = None) -> dict:
        """Process after the LLM has generated a response."""
        if not self.valves.ENABLED:
            return body

        messages = body.get("messages", [])
        model = body.get("model", "unknown")

        reasoning_text = ""
        response_text = ""
        for msg in reversed(messages):
            if msg.get("role") == "assistant":
                content = msg.get("content", "")
                if isinstance(content, str):
                    reasoning_text = extract_reasoning(content)
                    response_text = strip_reasoning(content)
                break

        reasoning_tokens = count_tokens(reasoning_text)
        response_tokens = count_tokens(response_text)

        prompt_tokens = 0
        for msg in messages:
            if msg.get("role") != "assistant":
                prompt_tokens += count_content_tokens(msg.get("content", ""))

        if "system" in body:
            prompt_tokens += count_content_tokens(body["system"])

        await self._send_async({
            "model": model,
            "prompt_tokens": prompt_tokens,
            "response_tokens": response_tokens,
            "reasoning_tokens": reasoning_tokens,
            "tokens_per_second": 0,
            "time_to_first_ms": 0,
            "reasoning_detected": reasoning_tokens > 0,
            "timestamp": int(time.time() * 1000),
        })

        return body
