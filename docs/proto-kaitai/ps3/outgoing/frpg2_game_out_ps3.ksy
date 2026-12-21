meta:
  id: frpg2_game_out_ps3
  title: Frpg2 game service - server to client, PS3 (reliable UDP)
  file-extension: bin
  endian: be
  ks-version: 0.9

doc: |
  One UDP datagram sent by the game service back to a DARK SOULS 2 PS3 client
  (BLUS41045) on port 50010.

  CONFIRMED ON PS3, 2026-08-05: a real console accepted these datagrams through
  the reliable-UDP handshake and the boot sequence, and reached in-game play.

  Much simpler than the inbound direction - no auth token, no packet-type byte,
  and the AAD is just the IV. The server is replying to a known peer address, so
  none of the demux machinery is needed:

    inbound  : token(8) || iv(11) || tag(16) || ptype(1) || ct   AAD = iv||token||ptype
    outbound :             iv(11) || tag(16)             || ct   AAD = iv

  The server never sends a connection prefix.

seq:
  - id: iv
    size: 11
  - id: tag
    size: 16
  - id: ciphertext
    size-eos: true
    doc: AES-CWC-128. Decrypts directly to a `rudp_packet`.

types:
  rudp_packet:
    doc: |
      The opcodes the server emits are SYN_ACK and ACK during setup, DAT /
      DAT_ACK for data, HBT for heartbeats, FIN_ACK on teardown.
    seq:
      - id: magic0
        contents: [0xF5]
      - id: magic1
        contents: [0x02]
      - id: local_low
        type: u1
      - id: seq_high
        type: u1
        doc: high nibble = local bits 8-11; low nibble = remote bits 8-11.
      - id: remote_low
        type: u1
      - id: opcode
        type: u1
        enum: rudp_opcode
      - id: trailer
        contents: [0xFF]
      - id: payload
        size-eos: true
        doc: |
          SYN_ACK carries the fixed 8 bytes 12 10 20 20 00 01 00 00 - differing
          from the client's SYN payload only in bytes 5-6.
          DAT / DAT_ACK carry a `fragment`.

  fragment:
    seq:
      - id: packet_counter
        type: u2le
      - id: compress_flag
        type: u1
      - id: unknown_1
        size: 3
      - id: total_payload_length
        type: u2
      - id: unknown_2
        type: u1
      - id: fragment_index
        type: u1
      - id: fragment_length
        type: u2
      - id: body
        size: fragment_length

  game_message:
    doc: |
      Two kinds, distinguished only here:

        REPLY - msg_type 0, msg_index copied from the request, and a 16-byte
                response header before the protobuf.
        PUSH  - unsolicited. msg_type 0x0320, msg_index 0xFFFFFFFF, and the real
                push id in PROTOBUF FIELD 1, as on PC (established
                2026-08-07). Driven end to end from this server (the
                banner, the regulation push and the bell toll all render on a
                real console), and independently corroborated by captures of
                FromSoftware's own live server, where every push arrives in
                exactly that shape.

      IMPORTANT - 16 client->server opcodes register NO response callback, so the
      client never parses a reply body for them. Confirmed live: the client
      reached in-game while 0x03A8 and 0x03B8 went unanswered. The PC reference
      classifies most of those as request/response, which is wrong for PS3. The
      full list is in ../../../protocol-map-ps3.md.
    seq:
      - id: header_size
        type: u4
        doc: Always 12.
      - id: msg_type
        type: u4
        doc: 0 for a reply. See the push caveat above.
      - id: msg_index
        type: u4le
        doc: |
          LITTLE-ENDIAN, while the two fields before it are big-endian.
          Echoed from the request for a reply, 0xFFFFFFFF for a push.

          This echo is the ONLY link between a response and its request: a reply
          carries msg_type 0, so without the index it cannot be attributed to an
          opcode at all. In a 15,573-message corpus it named all 7,739 responses,
          which are half the traffic.
      - id: response_header
        type: response_header
        if: msg_type == 0
        doc: |
          Present ONLY on replies, which makes a reply's total header 28 bytes
          against a push's 12. An earlier dsotool corpus build that ignored the
          distinction misplaced 42% of its output. An empty reply body is normal and common.
      - id: protobuf_body
        size-eos: true
        doc: |
          May contain protobuf GROUPS (wire types 3/4). The
          RequestGetRightMatchingArea response is entirely groups: a repeated
          `field 1 group { area_id, population }`.

          MEASURED from FromSoftware's live server, 97 of 97 responses: exactly
          THREE areas, sorted by population DESCENDING. A server that returns a
          different count, or an unsorted list, is not reproducing the original.

  response_header:
    doc: |
      {0, 1, 0, 0} written LITTLE-ENDIAN here. The TCP response header holds the
      same values BIG-endian - they look identical in a hexdump only because the
      values are small. Do not share a codec between the two.
    seq:
      - id: unknown_0
        type: u4le
        doc: Always 0.
      - id: unknown_1
        type: u4le
        doc: Always 1.
      - id: unknown_2
        type: u4le
        doc: Always 0.
      - id: unknown_3
        type: u4le
        doc: Always 0.

enums:
  rudp_opcode:
    0x02: syn
    0x03: rack
    0x04: dat
    0x05: hbt
    0x06: fin
    0x07: rst
    0x08: dat_frag
    0x31: ack
    0x32: syn_ack
    0x34: dat_ack
    0x36: fin_ack
    0x38: dat_frag_ack

  # Push opcodes the CLIENT registers handlers for, i.e. what the server may send.
  # Recovered by decompilation; the alias blocks are the biggest divergence from
  # the PC reference.
  #
  # DOCUMENTARY: this enum is reference material only - it is not wired to any
  # field. The real push identity lives in protobuf field 1 of the message body
  # (msg_type 0x0320 carries none of it; see game_message above).
  #
  # The alias blocks ARE individually resolved: ../../../protocol-map-ps3.md §5.2
  # (2026-08-05) gives exact opcode formulas for all 33, cross-checked against
  # live capture 2026-08-08. The names below encode role and mode.
  push_opcode:
    0x0389: management_text          # special-cased; banner, upper left, after login
    # CONFIRMED LIVE 2026-08-06: not DS3-only. Replaces one whole resource file in
    # the running client -- a param or an FMG -- applied on the next frame with no
    # restart. In each RegulationFileDiffData, version_required (field 2) must
    # equal the holder's current version, read as 11500 on a v1.15 client; nothing
    # in the protocol reports it, and whether it is the build number or the loaded
    # regulation's version is open (tasks/regulation-push-038b.md:595-602).
    # version_new (field 1) becomes the holder's version.
    0x038b: regulation_file_update    # special-cased; live resource replacement
    0x038c: player_info_upload_config  # special-cased; upload scheduling only
    0x039b: push_request_summon_sign
    0x039c: push_request_reject_sign
    0x039d: push_request_remove_sign
    0x03a5: push_request_summon_mirror_knight_sign
    0x03a6: push_request_reject_mirror_knight_sign
    0x03a7: push_request_remove_mirror_knight_sign
    0x03aa: push_request_evaluate_blood_message
    # BreakIn registers SIXTEEN push handlers, 0x03B9-0x03C8: four message types
    # x four modes each. The PC reference's 0x03FB/0x03FC/0x03FD DO NOT EXIST in
    # this client - a server using them would never have a push dispatched.
    # Formula (§5.2.2, cross-checked by live capture 2026-08-08):
    # opcode = 0x03B9 + 4*mode + role, role 0=Target 1=Reject 2=Allow 3=Remove.
    # Mode 0 (0x03B9-0x03BC) is the quartet ordinary invasions exercise. Role 3
    # is registered but has NO handler - a RemoveBreakInTarget push on any of
    # the sixteen is silently discarded.
    0x03b9: break_in_target_mode0
    0x03ba: break_in_reject_mode0
    0x03bb: break_in_allow_mode0
    0x03bc: break_in_remove_mode0
    0x03bd: break_in_target_mode1
    0x03be: break_in_reject_mode1
    0x03bf: break_in_allow_mode1
    0x03c0: break_in_remove_mode1
    0x03c1: break_in_target_mode2
    0x03c2: break_in_reject_mode2
    0x03c3: break_in_allow_mode2
    0x03c4: break_in_remove_mode2
    0x03c5: break_in_target_mode3
    0x03c6: break_in_reject_mode3
    0x03c7: break_in_allow_mode3
    0x03c8: break_in_remove_mode3
    # Visitor registers NINE, 0x03C9-0x03D1: three message types x three modes.
    # The PC reference lists only the last three and claims 0x03C9 is an
    # unregistered bell push - on PS3 0x03C9 is the first Visitor alias.
    # Formula (§5.2.3): opcode = 0x03C9 + 3*mode + role, role 0=Visit
    # 1=RejectVisit 2=RemoveVisitor. All nine are live - no dead aliases.
    0x03c9: visit_mode0
    0x03ca: reject_visit_mode0
    0x03cb: remove_visitor_mode0
    0x03cc: visit_mode1
    0x03cd: reject_visit_mode1
    0x03ce: remove_visitor_mode1
    0x03cf: visit_mode2
    0x03d0: reject_visit_mode2
    0x03d1: remove_visitor_mode2
    # QuickMatch registers EIGHT, 0x03E0-0x03E7: four message types x two modes.
    # The PC reference lists only the four odd values.
    # Formula (§5.2.4, confirmed by live capture):
    # opcode = 0x03E0 + 2*role + (1-mode) - MODE-INVERTED: mode 0 owns the ODD
    # aliases, mode 1 the EVEN ones. Role 0=Join 1=Reject 2=Allow 3=Remove.
    # All eight are live; every client registers both parities, so only the ROLE
    # is testable in-game - the venue-matched parity is correct behaviour, the
    # other is merely tolerated.
    0x03e0: quick_match_join_mode1
    0x03e1: quick_match_join_mode0
    0x03e2: quick_match_reject_mode1
    0x03e3: quick_match_reject_mode0
    0x03e4: quick_match_allow_mode1
    0x03e5: quick_match_allow_mode0
    0x03e6: quick_match_remove_mode1
    0x03e7: quick_match_remove_mode0
    # PushRequestNotifyRingBell, not a session-disconnect push: GetTypeName in
    # this binary returns Frpg2RequestMessage.PushRequestNotifyRingBell, and it
    # has been driven live -- a player outside the belfry, not in the session,
    # heard the bell (internal/server/game/bell.go:174-180).
    #
    # Body: {push_id, reporting_host_player_id, map_id_of_the_belfry_rung,
    # empty bytes}. Field 2 is the HOST who reported the ring after dying, not
    # the invader who pulled the lever. Settled across 27 captured tolls.
    #
    # THE CLIENT READS NONE OF IT. It sets a boolean latch and the loaded map's
    # script asks IsBellRung(). Confirmed by experiment 2026-08-08: an unfiltered
    # toll claiming Belfry Luna rang in Belfry Sol AND in Sinner's Rise. So the
    # map id in the body decides nothing on the client, and any restriction has
    # to be applied server-side by choosing who to send to.
    0x03ef: push_request_notify_ring_bell
