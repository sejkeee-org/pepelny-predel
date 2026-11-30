extends SceneTree

func _initialize() -> void:
	call_deferred("run_test")

func run_test() -> void:
	var scene = load("res://main.tscn").instantiate()
	root.add_child(scene)
	var packet := PackedByteArray()
	packet.resize(245)
	packet[0] = 2
	packet[1] = 200
	packet[2] = 11
	packet[10] = 96
	packet[11] = 9
	packet[12] = 1
	packet[16] = 3
	packet[20] = 1
	packet[21] = 1
	packet[22] = 1
	packet[23] = 22
	packet[44] = 100
	packet[32 + 2 * 12 + 10] = 1
	packet[224 + 4] = 1
	packet[244] = 5
	scene._read_snapshot(packet)
	if scene.current_spells[0] != 1 or scene.current_mana[0] != 3 or scene.landing_seconds != 22 or not scene.loot_nodes[0].visible or not scene.wall_nodes[0].visible or not scene.zone_nodes[0].visible or not scene.ping_node.visible or not scene.players[1].position.is_equal_approx(Vector3(10, 0, 0)):
		push_error("snapshot decode failed")
		quit(1)
		return
	packet[1] = 202
	packet[5] = 20
	packet[30] = 255
	packet[31] = 255
	packet[44] = 102
	packet[55] = 0x11
	scene._read_snapshot(packet)
	scene.remote_render_tick = 3017.0
	scene._render_remote_players(0.0)
	if absf(scene.players[1].position.x - 10.1) > 0.01 or scene.cast_animation_skill[1] != 0 or not scene.spell_fx[0].visible:
		push_error("remote movement or spell cast was not reconstructed")
		quit(1)
		return
	var next_effect: int = scene.next_spell_fx
	packet[1] = 204
	packet[5] = 22
	scene._read_snapshot(packet)
	if scene.next_spell_fx != next_effect or scene.down_loss_percent != 0 or scene.up_loss_percent != 0:
		push_error("one cast event played more than once or clean UDP traffic reported lost")
		quit(1)
		return
	packet[1] = 210
	packet[5] = 26
	packet[30] = 239
	packet[44] = 108
	scene._read_snapshot(packet)
	if scene.down_loss_percent != 33 or scene.up_loss_percent != 17:
		push_error("UDP loss counters are incorrect: down=%d up=%d" % [scene.down_loss_percent, scene.up_loss_percent])
		quit(1)
		return
	scene.remote_render_tick = 3020.0
	scene._render_remote_players(0.0)
	var previous_x: float = scene.players[1].position.x
	for frame in 6:
		scene._render_remote_players(1.0 / 64.0)
		var next_x: float = scene.players[1].position.x
		if next_x < previous_x or next_x - previous_x > 0.11:
			push_error("remote player jerked after a missing snapshot")
			quit(1)
			return
		previous_x = next_x
	var frames_before: int = scene.remote_frame_ticks.size()
	var batch: Array[PackedByteArray] = []
	for low_byte in [216, 212, 214]:
		var queued: PackedByteArray = packet.duplicate()
		queued[1] = low_byte
		batch.append(queued)
	scene._read_latest_snapshot(batch)
	if scene.network_tick != 3032 or scene.remote_frame_ticks.size() != frames_before + 1 or scene.down_loss_percent != 22:
		push_error("delayed UDP burst applied more than one correction or counted received packets as lost")
		quit(1)
		return
	quit(0)
