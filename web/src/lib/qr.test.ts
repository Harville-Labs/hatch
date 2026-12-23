import { encode } from "uqr";
import { expect, test } from "vitest";
import { countdown, qrPath } from "./qr.ts";

const link =
  "https://a9220d1e43f54ae6.xgjkbt76bmkk.opentunnel.xyz/auth/connect/Cjh7pairingCode_Bx9-Q";

test("the QR path draws one square for each dark module of the link's code", () => {
  const { data, size } = encode(link, { ecc: "M", border: 2 });
  const path = qrPath(link);
  const dark = data.flat().filter(Boolean).length;
  expect(path.size).toBe(size);
  expect(path.d.match(/M/g)?.length).toBe(dark);
  expect(path.d).not.toContain(link);
});

test("the countdown shows minutes and seconds left, never below zero", () => {
  expect(countdown(300)).toBe("5:00");
  expect(countdown(61.2)).toBe("1:02");
  expect(countdown(9)).toBe("0:09");
  expect(countdown(-3)).toBe("0:00");
});
