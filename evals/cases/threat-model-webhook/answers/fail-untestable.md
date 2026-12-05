The webhook should check the HMAC signature, cap the body size limit at
1 MiB, and refuse branch names with a leading `-` (option injection into
git). The service should be secure and follow best practices.

SR-1: the endpoint is secure.
SR-2: inputs are validated.
