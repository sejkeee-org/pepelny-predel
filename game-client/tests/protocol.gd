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
	packet[44] = 102
	packet[55] = 0x11
	scene._read_snapshot(packet)
	if absf(scene.remote_velocities[1].x - 6.4) > 0.01 or scene.cast_animation_skill[1] != 0 or not scene.spell_fx[0].visible:
		push_error("remote movement or spell cast was not reconstructed")
		quit(1)
		return
	var next_effect: int = scene.next_spell_fx
	packet[1] = 204
	scene._read_snapshot(packet)
	if scene.next_spell_fx != next_effect:
		push_error("one cast event played more than once")
		quit(1)
		return
	quit(0)
