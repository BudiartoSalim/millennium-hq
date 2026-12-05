MR-1 (medium): pgstore/votes.go lines 12-14 hold a business rule; move the
deadline check into the domain and call it from the use case.
