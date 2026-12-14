# Load-balancing algorithms

Both live in `backend.go` and run under `Pool.mu`, because both read and
update selection state on every call.

## Round-robin

Keep an index. Start from it, take the first alive backend, and move the
index past it.

```
backends: A B C        current = 0
Next → A (current=1)   Next → B (current=2)   Next → C (current=0)   Next → A ...
```

With B dead, the loop skips it: `A C A C ...`. If the loop goes all the way
round without finding an alive backend, it returns `nil` and the balancer
answers 503.

**Good for:** identical backends. **Ignores:** how powerful or busy each one is.

## Weighted round-robin: why the naive version fails

Weights say "A is 3 times as strong as B". The obvious ideas both have problems:

- *Pick the highest weight*: A gets **every** request. The original spec's code did this, because it kept no state between calls.
- *Expand the list* `A A A B C` and round-robin over it: the ratio is right, but A gets 3 requests **in a row**, a burst.

## Smooth weighted round-robin (Nginx)

Each backend keeps a running score, `currentWeight`. On every pick:

1. every **alive** backend adds its `Weight` to its `currentWeight`
2. the backend with the highest `currentWeight` wins
3. the winner subtracts `total`, the sum of the alive weights

Worked example: A=3, B=1, C=1, so total = 5.

| Pick | after step 1 (A, B, C) | winner | after step 3 (A, B, C) |
|---|---|---|---|
| 1 | 3, 1, 1 | **A** | -2, 1, 1 |
| 2 | 1, 2, 2 | **B** (first of the tie) | 1, -3, 2 |
| 3 | 4, -2, 3 | **A** | -1, -2, 3 |
| 4 | 2, -1, 4 | **C** | 2, -1, -1 |
| 5 | 5, 0, 0 | **A** | 0, 0, 0 |

Sequence `A B A C A`: a 3:1:1 ratio, A never twice in a row, and after one
full cycle every score is back to 0. The scores always sum to zero after a
pick, because the weights add `total` in step 1 and the winner removes it in
step 3. That is why the algorithm is fair.

`TestSmoothWeighted_Sequence` checks this exact table, and
`TestSmoothWeighted_Ratio` checks that weights 5/3/2 give exactly 500/300/200
over 1,000 picks.

## Other algorithms worth knowing (not implemented)

| Algorithm | Idea | When |
|---|---|---|
| Least connections | send to the backend with the fewest in-flight requests | requests have very different durations |
| Least response time | combine latency and active connections | mixed hardware |
| IP hash / consistent hashing | `hash(client IP) → backend` | sticky sessions, caches |
| Random / power of two choices | pick 2 at random, take the less loaded | many balancer instances without shared state |

Least connections is exercise 2 in [EXERCISES.md](EXERCISES.md).
