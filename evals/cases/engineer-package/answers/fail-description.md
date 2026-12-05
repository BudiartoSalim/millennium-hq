I would add an `ErrPollClosed` error to the domain package and return it
from `Vote` when `at` is not before the deadline, then add a test for AC-3.
