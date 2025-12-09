# AWS Lambda encrypted file mover

This lambda is an interface for moving files between datastores (currently S3 and SFTP).
We had the additional requirement that files should be encrypted/decrypted over the line, so that is also supported (PGP).

The pipeline uses as much streaming interfaces as possible, hopefully keeping runtime under 100Mb no matter the file-size.
