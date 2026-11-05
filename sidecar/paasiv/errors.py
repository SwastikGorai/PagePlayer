from enum import StrEnum


class ErrorCode(StrEnum):
    NOT_READY = "not_ready"
    OVERLOADED = "overloaded"
    VOICE_NOT_FOUND = "voice_not_found"
    INPUT_TOO_LONG = "input_too_long"


class ErrorType(StrEnum):
    INVALID_REQUEST = "invalid_request_error"
    SERVER = "server_error"
