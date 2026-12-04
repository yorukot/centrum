#!/usr/bin/env python3
"""Lucky Number: guess five numbers in a row and win the flag."""
import datetime
import os
import random
import socketserver
import time

ROUNDS = 5
LOW, HIGH = 1, 1_000_000
FLAG_FILE = os.path.join(os.path.dirname(os.path.abspath(__file__)), "flag.txt")


class Game(socketserver.StreamRequestHandler):
    timeout = 120  # seconds of silence before we hang up

    def say(self, text, end="\n"):
        self.wfile.write((text + end).encode())
        self.wfile.flush()

    def handle(self):
        try:
            self.play()
        except (OSError, ValueError):
            pass  # player hung up

    def play(self):
        now = int(time.time())
        rng = random.Random(now)  # every player gets their own generator
        clock = datetime.datetime.fromtimestamp(now, datetime.timezone.utc)
        self.say("=== Lucky Number ===")
        self.say(f"Server time: {clock:%Y-%m-%d %H:%M:%S} UTC")
        self.say(f"I'm thinking of a number between {LOW} and {HIGH}.")
        self.say(f"Guess it {ROUNDS} times in a row and the flag is yours.")
        for rnd in range(1, ROUNDS + 1):
            secret = rng.randint(LOW, HIGH)
            self.say(f"Round {rnd}/{ROUNDS}. Your guess: ", end="")
            line = self.rfile.readline(64)
            if not line:
                return
            try:
                guess = int(line.strip())
            except ValueError:
                self.say("That is not a number. Bye.")
                return
            if guess != secret:
                self.say(f"Nope, it was {secret}. Better luck next time!")
                return
            self.say("Lucky!")
        with open(FLAG_FILE) as fh:
            self.say(f"Five in a row? Nobody is that lucky. Here you go: {fh.read().strip()}")


class Server(socketserver.ThreadingTCPServer):
    allow_reuse_address = True
    daemon_threads = True


if __name__ == "__main__":
    port = int(os.environ.get("PORT", "31003"))
    print(f"lucky-number listening on :{port}", flush=True)
    with Server(("0.0.0.0", port), Game) as srv:
        srv.serve_forever()
