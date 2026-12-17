package store

import "fmt"

// Power commands live only in the coordinator's private record. Only the
// boolean is decoded into a Machine for probes, jobs and status responses.
func (s *Store) SetPowerCommands(name, wake, sleep string) error {
	on := "true"
	if wake == "" {
		on = "false"
	}
	result, err := s.db.Exec(`UPDATE machines SET data=json_set(data,
 '$._wake',?1,'$._sleep',?2,'$.command_power',json(?3),'$.auto_sleep',json(?3),'$.wake_failures',0)
 WHERE name=?4`, wake, sleep, on, name)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return fmt.Errorf("unknown machine %q", name)
	}
	return err
}

func (s *Store) PowerCommands(name string) (wake, sleep string, err error) {
	err = s.db.QueryRow(`SELECT json_extract(data,'$._wake'),json_extract(data,'$._sleep') FROM machines WHERE name=? AND json_extract(data,'$.command_power')`, name).Scan(&wake, &sleep)
	return
}
